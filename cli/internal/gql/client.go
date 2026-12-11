package gql

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/wundergraph/graphql-go-tools/v2/pkg/apollocompatibility"
	"github.com/wundergraph/graphql-go-tools/v2/pkg/ast"
	"github.com/wundergraph/graphql-go-tools/v2/pkg/astnormalization"
	"github.com/wundergraph/graphql-go-tools/v2/pkg/astvalidation"
	"github.com/wundergraph/graphql-go-tools/v2/pkg/operationreport"
	"github.com/wundergraph/graphql-go-tools/v2/pkg/variablesvalidation"

	"github.com/wundergraph/skills/cli/internal/output"
)

type SearchMatch struct {
	Kind       string   `json:"kind"` // "type" | "field" | "input" | "enum"
	Coordinate string   `json:"coordinate"`
	FieldType  string   `json:"fieldType,omitempty"`
	Subgraphs  []string `json:"subgraphs,omitempty"`
}

// SearchGraph searches composed field/type ownership with a strict bound on results.
func SearchGraph(comp ComposeResult, query string, limit int) ([]SearchMatch, int) {
	return SearchGraphPaged(comp, query, 0, limit)
}

// SearchGraphPaged searches composed field/type ownership with offset+limit pagination.
func SearchGraphPaged(comp ComposeResult, query string, offset, limit int) ([]SearchMatch, int) {
	q := strings.ToLower(strings.TrimSpace(query))
	var all []SearchMatch
	seenTypes := make(map[string]bool)

	for _, fo := range comp.Ownership {
		if !seenTypes[fo.TypeName] && (q == "" || strings.Contains(strings.ToLower(fo.TypeName), q)) {
			seenTypes[fo.TypeName] = true
			all = append(all, SearchMatch{
				Kind:       "type",
				Coordinate: fo.TypeName,
				Subgraphs:  fo.Subgraphs,
			})
		}
		coord := fo.TypeName + "." + fo.FieldName
		if q == "" || strings.Contains(strings.ToLower(coord), q) || strings.Contains(strings.ToLower(fo.FieldType), q) {
			all = append(all, SearchMatch{
				Kind:       "field",
				Coordinate: coord,
				FieldType:  fo.FieldType,
				Subgraphs:  fo.Subgraphs,
			})
		}
	}
	total := len(all)
	if offset < 0 {
		offset = 0
	}
	if offset >= total {
		return []SearchMatch{}, total
	}
	all = all[offset:]
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all, total
}

type SchemaSlice struct {
	RootTypes  []string            `json:"rootTypes"`
	Depth      int                 `json:"depth"`
	TypesCount int                 `json:"typesCount"`
	Owners     map[string][]string `json:"owners"` // type -> subgraphs
	SDL        string              `json:"sdl"`
}

// SliceSchema returns a bounded BFS slice of a GraphQL schema starting at rootTypes
// up to `depth` hops so coding agents never blow context loading full supergraphs.
func SliceSchema(schemaSDL string, comp *ComposeResult, rootTypes []string, depth int) (*SchemaSlice, []output.Diagnostic) {
	doc, diags := ParseDocument(schemaSDL, "<schema>")
	if len(diags) > 0 {
		return nil, diags
	}
	if depth <= 0 {
		depth = 2
	}

	// Index definitions by type name
	typeSDL := make(map[string]string)
	refsByType := make(map[string][]string)

	for i := range doc.ObjectTypeDefinitions {
		name := doc.ObjectTypeDefinitionNameString(i)
		var lines []string
		for _, fr := range doc.ObjectTypeDefinitions[i].FieldsDefinition.Refs {
			f := doc.FieldDefinitions[fr]
			fn := doc.FieldDefinitionNameString(fr)
			ts := TypeString(doc, f.Type)
			lines = append(lines, fmt.Sprintf("  %s%s: %s", fn, formatFieldArgs(doc, f), ts))
			refsByType[name] = append(refsByType[name], NamedTypeOf(doc, f.Type))
			for _, ar := range f.ArgumentsDefinition.Refs {
				refsByType[name] = append(refsByType[name], NamedTypeOf(doc, doc.InputValueDefinitions[ar].Type))
			}
		}
		typeSDL[name] = fmt.Sprintf("type %s {\n%s\n}", name, strings.Join(lines, "\n"))
	}
	for i := range doc.InterfaceTypeDefinitions {
		name := doc.InterfaceTypeDefinitionNameString(i)
		var lines []string
		for _, fr := range doc.InterfaceTypeDefinitions[i].FieldsDefinition.Refs {
			f := doc.FieldDefinitions[fr]
			fn := doc.FieldDefinitionNameString(fr)
			lines = append(lines, fmt.Sprintf("  %s%s: %s", fn, formatFieldArgs(doc, f), TypeString(doc, f.Type)))
			refsByType[name] = append(refsByType[name], NamedTypeOf(doc, f.Type))
		}
		typeSDL[name] = fmt.Sprintf("interface %s {\n%s\n}", name, strings.Join(lines, "\n"))
	}
	for i := range doc.InputObjectTypeDefinitions {
		name := doc.InputObjectTypeDefinitionNameString(i)
		var lines []string
		for _, ir := range doc.InputObjectTypeDefinitions[i].InputFieldsDefinition.Refs {
			in := doc.InputValueDefinitionNameString(ir)
			ts := TypeString(doc, doc.InputValueDefinitions[ir].Type)
			lines = append(lines, fmt.Sprintf("  %s: %s", in, ts))
			refsByType[name] = append(refsByType[name], NamedTypeOf(doc, doc.InputValueDefinitions[ir].Type))
		}
		typeSDL[name] = fmt.Sprintf("input %s {\n%s\n}", name, strings.Join(lines, "\n"))
	}
	for i := range doc.EnumTypeDefinitions {
		name := doc.EnumTypeDefinitionNameString(i)
		var vals []string
		for _, vr := range doc.EnumTypeDefinitions[i].EnumValuesDefinition.Refs {
			vals = append(vals, "  "+doc.EnumValueDefinitionNameString(vr))
		}
		typeSDL[name] = fmt.Sprintf("enum %s {\n%s\n}", name, strings.Join(vals, "\n"))
	}
	for i := range doc.UnionTypeDefinitions {
		name := doc.UnionTypeDefinitionNameString(i)
		var members []string
		for _, mr := range doc.UnionTypeDefinitions[i].UnionMemberTypes.Refs {
			m := NamedTypeOf(doc, mr)
			members = append(members, m)
			refsByType[name] = append(refsByType[name], m)
		}
		typeSDL[name] = fmt.Sprintf("union %s = %s", name, strings.Join(members, " | "))
	}
	for i := range doc.ScalarTypeDefinitions {
		name := doc.ScalarTypeDefinitionNameString(i)
		if !IsBuiltinScalar(name) {
			typeSDL[name] = "scalar " + name
		}
	}

	// BFS up to depth
	type qItem struct {
		name string
		d    int
	}
	visited := make(map[string]bool)
	var queue []qItem
	for _, rt := range rootTypes {
		if _, ok := typeSDL[rt]; ok && !visited[rt] {
			visited[rt] = true
			queue = append(queue, qItem{rt, 0})
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.d >= depth {
			continue
		}
		for _, next := range refsByType[cur.name] {
			if IsBuiltinScalar(next) || visited[next] {
				continue
			}
			if _, ok := typeSDL[next]; ok {
				visited[next] = true
				queue = append(queue, qItem{next, cur.d + 1})
			}
		}
	}

	owners := make(map[string][]string)
	if comp != nil {
		tmp := make(map[string]map[string]bool)
		for _, fo := range comp.Ownership {
			if !visited[fo.TypeName] {
				continue
			}
			if tmp[fo.TypeName] == nil {
				tmp[fo.TypeName] = make(map[string]bool)
			}
			for _, sg := range fo.Subgraphs {
				tmp[fo.TypeName][sg] = true
			}
		}
		for t, m := range tmp {
			owners[t] = sortedMapKeys(m)
		}
	}

	names := sortedMapKeys(visited)
	var blocks []string
	for _, n := range names {
		blocks = append(blocks, typeSDL[n])
	}
	return &SchemaSlice{
		RootTypes:  rootTypes,
		Depth:      depth,
		TypesCount: len(names),
		Owners:     owners,
		SDL:        strings.Join(blocks, "\n\n") + "\n",
	}, nil
}

type OperationValidationResult struct {
	Valid         bool                `json:"valid"`
	OperationHash string              `json:"operationHash"`
	UsesDefer     bool                `json:"usesDefer"`
	MissingFields []string            `json:"missingFields,omitempty"`
	Diagnostics   []output.Diagnostic `json:"diagnostics"`
	Warnings      []output.Diagnostic `json:"warnings,omitempty"`
}

// ValidateOperation validates a GraphQL client operation (and optional JSON variables)
// against a schema using graphql-go-tools/v2 astvalidation + variablesvalidation,
// plus checks custom-scalar variable mismatches (e.g. String passed to DateTime) and @defer.
func ValidateOperation(schemaSDL, opSDL, variablesJSON string, apolloCompat bool) OperationValidationResult {
	res := OperationValidationResult{
		Diagnostics: []output.Diagnostic{},
		Warnings:    []output.Diagnostic{},
	}

	if h, err := HashOperation(opSDL); err == nil {
		res.OperationHash = h
	}

	defDoc, sDiags := ParseAndMergeSchema(schemaSDL, "<schema>")
	if len(sDiags) > 0 {
		res.Diagnostics = append(res.Diagnostics, sDiags...)
		return res
	}

	opDoc, oDiags := ParseDocument(opSDL, "<operation>")
	if len(oDiags) > 0 {
		res.Diagnostics = append(res.Diagnostics, oDiags...)
		return res
	}

	// Detect @defer usage
	for i := range opDoc.Directives {
		if opDoc.DirectiveNameString(i) == "defer" {
			res.UsesDefer = true
		}
	}

	var opts []astvalidation.Option
	if apolloCompat {
		opts = append(opts, astvalidation.WithApolloCompatibilityFlags(apollocompatibility.Flags{
			UseGraphQLValidationFailedStatus: true,
		}))
	}
	validator := astvalidation.DefaultOperationValidator(opts...)
	rep := &operationreport.Report{}
	astnormalization.NormalizeOperation(opDoc, defDoc, rep)
	if !rep.HasErrors() {
		validator.Validate(opDoc, defDoc, rep)
	}
	if rep.HasErrors() {
		vDiags := ReportToDiagnostics(rep, "<operation>", "")
		for _, d := range vDiags {
			if strings.Contains(d.Message, "is not defined on type") || strings.Contains(d.Message, "cannot query field") {
				res.MissingFields = append(res.MissingFields, d.Message)
			}
			res.Diagnostics = append(res.Diagnostics, d)
		}
	}

	// Explicitly check String variable passed to custom scalar (e.g. DateTime/UUID/Decimal)
	// which permissive gateways sometimes allow but strict GraphQL validation rejects.
	customScalars := make(map[string]bool)
	for i := range defDoc.ScalarTypeDefinitions {
		sn := defDoc.ScalarTypeDefinitionNameString(i)
		if !IsBuiltinScalar(sn) {
			customScalars[sn] = true
		}
	}
	if len(opDoc.OperationDefinitions) > 0 {
		op := opDoc.OperationDefinitions[0]
		for _, vref := range op.VariableDefinitions.Refs {
			vType := NamedTypeOf(opDoc, opDoc.VariableDefinitions[vref].Type)
			if vType == "String" {
				// Look for arg uses of this variable against custom scalar args
				vName := opDoc.VariableValueNameString(opDoc.VariableDefinitions[vref].VariableValue.Ref)
				for _, d := range res.Diagnostics {
					if strings.Contains(d.Message, "$"+vName) {
						goto nextVar
					}
				}
				// Check if any field argument expects a custom scalar while $vName is String
				for fi := range opDoc.Fields {
					for _, ar := range opDoc.Fields[fi].Arguments.Refs {
						av := opDoc.ArgumentValue(ar)
						if av.Kind == ast.ValueKindVariable && opDoc.VariableValueNameString(av.Ref) == vName {
							an := opDoc.ArgumentNameString(ar)
							if expected := findArgNamedType(defDoc, opDoc.FieldNameString(fi), an); customScalars[expected] {
								res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
									Severity: "error",
									Rule:     "SCALAR_VARIABLE_MISMATCH",
									Message:  fmt.Sprintf("Variable $%s is declared as String but passed to argument %q expecting custom scalar %s.", vName, an, expected),
									Hint:     fmt.Sprintf("Change variable declaration from `$%s: String` to `$%s: %s`.", vName, vName, expected),
								})
							}
						}
					}
				}
			}
		nextVar:
		}
	}

	// Validate JSON variables if provided
	if strings.TrimSpace(variablesJSON) != "" {
		vv := variablesvalidation.NewVariablesValidator(variablesvalidation.VariablesValidatorOptions{})
		if err := vv.Validate(opDoc, defDoc, []byte(variablesJSON)); err != nil {
			res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
				Severity: "error",
				Rule:     "VARIABLES_VALIDATION_FAILED",
				Message:  err.Error(),
				Hint:     "Fix variable types/values to match the operation's variable definitions.",
			})
		}
	}

	res.Valid = len(res.Diagnostics) == 0
	return res
}

func findArgNamedType(defDoc *ast.Document, fieldName, argName string) string {
	for i := range defDoc.FieldDefinitions {
		if defDoc.FieldDefinitionNameString(i) != fieldName {
			continue
		}
		for _, ar := range defDoc.FieldDefinitions[i].ArgumentsDefinition.Refs {
			if defDoc.InputValueDefinitionNameString(ar) == argName {
				return NamedTypeOf(defDoc, defDoc.InputValueDefinitions[ar].Type)
			}
		}
	}
	return ""
}

// CanonicalOperationBody parses and prints a canonical GraphQL operation body,
// returning an error if the document fails to parse.
func CanonicalOperationBody(opSDL string) (string, error) {
	minified, err := MinifyDocument(opSDL)
	if err != nil {
		return "", err
	}
	return minified, nil
}

// HashOperation computes a deterministic SHA-256 persisted operation hash over
// the canonical operation body (rejecting unparseable GraphQL).
func HashOperation(opSDL string) (string, error) {
	minified, err := CanonicalOperationBody(opSDL)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(minified))
	return hex.EncodeToString(sum[:]), nil
}

type PersistedManifestEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Body string `json:"body"`
}

// ConvertApolloManifest parses an Apollo persisted query JSON manifest and normalizes it.
func ConvertApolloManifest(raw []byte) ([]PersistedManifestEntry, error) {
	var parsed struct {
		Operations []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Body string `json:"body"`
		} `json:"operations"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]PersistedManifestEntry, 0, len(parsed.Operations))
	for _, op := range parsed.Operations {
		id := op.ID
		body := op.Body
		if id == "" {
			canon, err := CanonicalOperationBody(op.Body)
			if err != nil {
				return nil, fmt.Errorf("invalid GraphQL operation %q: %w", op.Name, err)
			}
			body = canon
			sum := sha256.Sum256([]byte(canon))
			id = hex.EncodeToString(sum[:])
		}
		out = append(out, PersistedManifestEntry{ID: id, Name: op.Name, Body: body})
	}
	return out, nil
}

type BisectResult struct {
	OriginalFields int    `json:"originalFields"`
	MinimalFields  int    `json:"minimalFields"`
	Iterations     int    `json:"iterations"`
	MinimalQuery   string `json:"minimalQuery"`
}

// BisectOperation delta-debugs top-level & nested selections of a GraphQL query
// using graphql-go-tools/v2 AST until the smallest query that still satisfies
// `stillFails(candidateSDL)` remains.
func BisectOperation(opSDL string, stillFails func(candidate string) bool) (*BisectResult, []output.Diagnostic) {
	doc, diags := ParseDocument(opSDL, "<operation>")
	if len(diags) > 0 {
		return nil, diags
	}
	if len(doc.OperationDefinitions) == 0 {
		return nil, []output.Diagnostic{{Severity: "error", Rule: "missing-operation", Message: "No operation to bisect."}}
	}

	origCount := countSelections(doc)
	best := opSDL
	iterations := 0

	// Iteratively prune selections while predicate still triggers
	changed := true
	for changed {
		changed = false
		curDoc, d := ParseDocument(best, "<operation>")
		if len(d) > 0 || len(curDoc.OperationDefinitions) == 0 {
			break
		}
		rootSS := curDoc.OperationDefinitions[0].SelectionSet
		var ssQueue []int
		ssQueue = append(ssQueue, rootSS)
		for qi := 0; qi < len(ssQueue); qi++ {
			ssRef := ssQueue[qi]
			refs := curDoc.SelectionSets[ssRef].SelectionRefs
			for _, sr := range refs {
				sel := curDoc.Selections[sr]
				if sel.Kind == ast.SelectionKindField && curDoc.Fields[sel.Ref].HasSelections {
					ssQueue = append(ssQueue, curDoc.Fields[sel.Ref].SelectionSet)
				}
			}
		}

		// Try removing individual selections from each selection set with >1 items
		for _, ssRef := range ssQueue {
			refs := curDoc.SelectionSets[ssRef].SelectionRefs
			if len(refs) <= 1 {
				continue
			}
			for idx := len(refs) - 1; idx >= 0; idx-- {
				// Rebuild candidate without selection at idx
				candDoc, _ := ParseDocument(best, "<operation>")
				if ssRef >= len(candDoc.SelectionSets) || idx >= len(candDoc.SelectionSets[ssRef].SelectionRefs) {
					continue
				}
				oldRefs := candDoc.SelectionSets[ssRef].SelectionRefs
				if len(oldRefs) <= 1 {
					continue
				}
				newRefs := make([]int, 0, len(oldRefs)-1)
				newRefs = append(newRefs, oldRefs[:idx]...)
				newRefs = append(newRefs, oldRefs[idx+1:]...)
				candDoc.SelectionSets[ssRef].SelectionRefs = newRefs

				printed, err := PrintDocument(candDoc)
				if err != nil {
					continue
				}
				iterations++
				if stillFails(printed) {
					best = printed
					changed = true
					break
				}
			}
			if changed {
				break
			}
		}
	}

	finalDoc, _ := ParseDocument(best, "<operation>")
	return &BisectResult{
		OriginalFields: origCount,
		MinimalFields:  countSelections(finalDoc),
		Iterations:     iterations,
		MinimalQuery:   best,
	}, nil
}

func countSelections(doc *ast.Document) int {
	if doc == nil {
		return 0
	}
	return len(doc.Fields)
}
