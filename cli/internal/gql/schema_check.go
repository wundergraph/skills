package gql

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/wundergraph/graphql-go-tools/v2/pkg/ast"

	"github.com/wundergraph/skills/cli/internal/output"
)

type SchemaChange struct {
	Severity      string `json:"severity"` // "breaking" | "dangerous" | "safe"
	Kind          string `json:"kind"`
	Coordinate    string `json:"coordinate"`
	Message       string `json:"message"`
	FalsePositive bool   `json:"falsePositiveHint,omitempty"`
	Hint          string `json:"hint,omitempty"`
}

type SchemaCheckResult struct {
	Passed        bool           `json:"passed"`
	BreakingCount int            `json:"breakingCount"`
	WarningCount  int            `json:"warningCount"`
	SafeCount     int            `json:"safeCount"`
	Changes       []SchemaChange `json:"changes"`
}

// DiffSchemas compares baseSDL vs candidateSDL using graphql-go-tools/v2 AST
// and classifies breaking, dangerous, and safe changes.
func DiffSchemas(baseSDL, candSDL string) (SchemaCheckResult, []output.Diagnostic) {
	res := SchemaCheckResult{Changes: []SchemaChange{}}
	baseDoc, bDiags := ParseDocument(baseSDL, "base.graphql")
	if len(bDiags) > 0 {
		return res, bDiags
	}
	candDoc, cDiags := ParseDocument(candSDL, "candidate.graphql")
	if len(cDiags) > 0 {
		return res, cDiags
	}

	baseObjs := extractObjectFieldMap(baseDoc)
	candObjs := extractObjectFieldMap(candDoc)

	for _, tn := range sortedMapKeys(baseObjs) {
		cFields, ok := candObjs[tn]
		if !ok {
			res.Changes = append(res.Changes, SchemaChange{
				Severity:   "breaking",
				Kind:       "TYPE_REMOVED",
				Coordinate: tn,
				Message:    fmt.Sprintf("Object type %q was removed.", tn),
				Hint:       "Deprecate fields first and verify zero client traffic over your retention window before removal.",
			})
			continue
		}
		for _, fn := range sortedMapKeys(baseObjs[tn]) {
			bField := baseObjs[tn][fn]
			cField, ok := cFields[fn]
			if !ok {
				res.Changes = append(res.Changes, SchemaChange{
					Severity:   "breaking",
					Kind:       "FIELD_REMOVED",
					Coordinate: tn + "." + fn,
					Message:    fmt.Sprintf("Field %q.%q was removed.", tn, fn),
					Hint:       "Mark @deprecated first or apply a scoped override only if traffic checks confirm zero active operations.",
				})
				continue
			}
			if bField.TypeStr != cField.TypeStr {
				sev := "breaking"
				if isSafeOutputTypeChange(bField.TypeStr, cField.TypeStr) {
					sev = "safe"
				}
				res.Changes = append(res.Changes, SchemaChange{
					Severity:   sev,
					Kind:       "FIELD_TYPE_CHANGED",
					Coordinate: tn + "." + fn,
					Message:    fmt.Sprintf("Field %q.%q changed type from %q to %q.", tn, fn, bField.TypeStr, cField.TypeStr),
				})
			}
			// Diff arguments on existing fields
			for _, an := range sortedMapKeys(bField.Args) {
				bArg := bField.Args[an]
				cArg, exists := cField.Args[an]
				if !exists {
					res.Changes = append(res.Changes, SchemaChange{
						Severity:   "breaking",
						Kind:       "FIELD_ARGUMENT_REMOVED",
						Coordinate: tn + "." + fn + "(" + an + ")",
						Message:    fmt.Sprintf("Argument %q was removed from field %q.%q.", an, tn, fn),
					})
					continue
				}
				if bArg.TypeStr != cArg.TypeStr {
					sev := "breaking"
					if isSafeInputTypeChange(bArg.TypeStr, cArg.TypeStr) {
						sev = "safe"
					}
					res.Changes = append(res.Changes, SchemaChange{
						Severity:   sev,
						Kind:       "FIELD_ARGUMENT_TYPE_CHANGED",
						Coordinate: tn + "." + fn + "(" + an + ")",
						Message:    fmt.Sprintf("Argument %q on %q.%q changed type from %q to %q.", an, tn, fn, bArg.TypeStr, cArg.TypeStr),
					})
				} else if !bArg.Required && cArg.Required {
					res.Changes = append(res.Changes, SchemaChange{
						Severity:   "breaking",
						Kind:       "REQUIRED_ARGUMENT_DEFAULT_REMOVED",
						Coordinate: tn + "." + fn + "(" + an + ")",
						Message:    fmt.Sprintf("Default value was removed from non-null argument %q (%s) on %q.%q; callers omitting %q will now fail.", an, cArg.TypeStr, tn, fn, an),
					})
				} else if bArg.HasDefault && cArg.HasDefault && bArg.DefaultVal != cArg.DefaultVal {
					res.Changes = append(res.Changes, SchemaChange{
						Severity:   "dangerous",
						Kind:       "ARGUMENT_DEFAULT_CHANGED",
						Coordinate: tn + "." + fn + "(" + an + ")",
						Message:    fmt.Sprintf("Default value for argument %q on %q.%q changed from %s to %s.", an, tn, fn, bArg.DefaultVal, cArg.DefaultVal),
					})
				}
			}
			for _, an := range sortedMapKeys(cField.Args) {
				if _, existed := bField.Args[an]; !existed {
					cArg := cField.Args[an]
					if cArg.Required {
						res.Changes = append(res.Changes, SchemaChange{
							Severity:   "breaking",
							Kind:       "REQUIRED_ARGUMENT_ADDED",
							Coordinate: tn + "." + fn + "(" + an + ")",
							Message:    fmt.Sprintf("Required argument %q (%s) without default value was added to %q.%q.", an, cArg.TypeStr, tn, fn),
						})
					} else {
						res.Changes = append(res.Changes, SchemaChange{
							Severity:   "safe",
							Kind:       "OPTIONAL_ARGUMENT_ADDED",
							Coordinate: tn + "." + fn + "(" + an + ")",
							Message:    fmt.Sprintf("Optional argument %q (%s) was added to %q.%q.", an, cArg.TypeStr, tn, fn),
						})
					}
				}
			}
		}
	}

	// Safe field additions
	for _, tn := range sortedMapKeys(candObjs) {
		bFields := baseObjs[tn]
		for _, fn := range sortedMapKeys(candObjs[tn]) {
			if _, existed := bFields[fn]; !existed {
				res.Changes = append(res.Changes, SchemaChange{
					Severity:   "safe",
					Kind:       "FIELD_ADDED",
					Coordinate: tn + "." + fn,
					Message:    fmt.Sprintf("Field %q.%q (%s) was added.", tn, fn, candObjs[tn][fn].TypeStr),
				})
			}
		}
	}

	// Input object diffs (removed input, removed input field, required input field added, incompatible type change)
	baseInputs := extractInputMap(baseDoc)
	candInputs := extractInputMap(candDoc)
	for _, inName := range sortedMapKeys(baseInputs) {
		cFields, ok := candInputs[inName]
		if !ok {
			res.Changes = append(res.Changes, SchemaChange{
				Severity:   "breaking",
				Kind:       "INPUT_TYPE_REMOVED",
				Coordinate: inName,
				Message:    fmt.Sprintf("Input type %q was removed.", inName),
			})
			continue
		}
		for _, fn := range sortedMapKeys(baseInputs[inName]) {
			bf := baseInputs[inName][fn]
			cf, ok := cFields[fn]
			if !ok {
				res.Changes = append(res.Changes, SchemaChange{
					Severity:   "breaking",
					Kind:       "INPUT_FIELD_REMOVED",
					Coordinate: inName + "." + fn,
					Message:    fmt.Sprintf("Input field %q.%q was removed.", inName, fn),
				})
				continue
			}
			if bf.TypeStr != cf.TypeStr && !isSafeInputTypeChange(bf.TypeStr, cf.TypeStr) {
				res.Changes = append(res.Changes, SchemaChange{
					Severity:   "breaking",
					Kind:       "INPUT_FIELD_TYPE_CHANGED",
					Coordinate: inName + "." + fn,
					Message:    fmt.Sprintf("Input field %q.%q changed type from %q to %q.", inName, fn, bf.TypeStr, cf.TypeStr),
				})
			} else if !bf.Required && cf.Required {
				res.Changes = append(res.Changes, SchemaChange{
					Severity:   "breaking",
					Kind:       "REQUIRED_INPUT_FIELD_DEFAULT_REMOVED",
					Coordinate: inName + "." + fn,
					Message:    fmt.Sprintf("Default value was removed from non-null input field %q.%q (%s).", inName, fn, cf.TypeStr),
				})
			} else if bf.HasDefault && cf.HasDefault && bf.DefaultVal != cf.DefaultVal {
				res.Changes = append(res.Changes, SchemaChange{
					Severity:   "dangerous",
					Kind:       "INPUT_FIELD_DEFAULT_CHANGED",
					Coordinate: inName + "." + fn,
					Message:    fmt.Sprintf("Default value for input field %q.%q changed from %s to %s.", inName, fn, bf.DefaultVal, cf.DefaultVal),
				})
			}
		}
		for _, fn := range sortedMapKeys(cFields) {
			if _, existed := baseInputs[inName][fn]; !existed && cFields[fn].Required {
				res.Changes = append(res.Changes, SchemaChange{
					Severity:   "breaking",
					Kind:       "REQUIRED_INPUT_FIELD_ADDED",
					Coordinate: inName + "." + fn,
					Message:    fmt.Sprintf("Required input field %q.%q (%s) without default was added.", inName, fn, cFields[fn].TypeStr),
				})
			}
		}
	}

	// Interface diffs
	baseIfaces := extractInterfaceMap(baseDoc)
	candIfaces := extractInterfaceMap(candDoc)
	for _, inf := range sortedMapKeys(baseIfaces) {
		cFields, ok := candIfaces[inf]
		if !ok {
			res.Changes = append(res.Changes, SchemaChange{
				Severity:   "breaking",
				Kind:       "INTERFACE_REMOVED",
				Coordinate: inf,
				Message:    fmt.Sprintf("Interface %q was removed.", inf),
			})
			continue
		}
		for _, fn := range sortedMapKeys(baseIfaces[inf]) {
			if _, ok := cFields[fn]; !ok {
				res.Changes = append(res.Changes, SchemaChange{
					Severity:   "breaking",
					Kind:       "INTERFACE_FIELD_REMOVED",
					Coordinate: inf + "." + fn,
					Message:    fmt.Sprintf("Interface field %q.%q was removed.", inf, fn),
				})
			}
		}
	}

	// Union diffs
	baseUnions := extractUnionMap(baseDoc)
	candUnions := extractUnionMap(candDoc)
	for _, un := range sortedMapKeys(baseUnions) {
		cMembers, ok := candUnions[un]
		if !ok {
			res.Changes = append(res.Changes, SchemaChange{
				Severity:   "breaking",
				Kind:       "UNION_REMOVED",
				Coordinate: un,
				Message:    fmt.Sprintf("Union %q was removed.", un),
			})
			continue
		}
		for _, m := range sortedMapKeys(baseUnions[un]) {
			if !cMembers[m] {
				res.Changes = append(res.Changes, SchemaChange{
					Severity:   "breaking",
					Kind:       "UNION_MEMBER_REMOVED",
					Coordinate: un + "." + m,
					Message:    fmt.Sprintf("Union member %q was removed from union %q.", m, un),
				})
			}
		}
	}

	// Object implements diffs
	baseImpls := extractObjectImplementsMap(baseDoc)
	candImpls := extractObjectImplementsMap(candDoc)
	for _, tn := range sortedMapKeys(baseImpls) {
		if _, ok := candObjs[tn]; !ok {
			continue
		}
		for _, inf := range sortedMapKeys(baseImpls[tn]) {
			if !candImpls[tn][inf] {
				res.Changes = append(res.Changes, SchemaChange{
					Severity:   "breaking",
					Kind:       "OBJECT_INTERFACE_REMOVED",
					Coordinate: tn + "." + inf,
					Message:    fmt.Sprintf("Object type %q no longer implements interface %q.", tn, inf),
				})
			}
		}
	}

	// Scalar diffs
	baseScalars := extractScalarSet(baseDoc)
	candScalars := extractScalarSet(candDoc)
	for _, sc := range sortedMapKeys(baseScalars) {
		if !candScalars[sc] {
			res.Changes = append(res.Changes, SchemaChange{
				Severity:   "breaking",
				Kind:       "SCALAR_REMOVED",
				Coordinate: sc,
				Message:    fmt.Sprintf("Scalar type %q was removed.", sc),
			})
		}
	}

	// Enum diffs (distinguish removed values [breaking] vs added values [dangerous/known false-positive])
	baseEnums := extractEnumMap(baseDoc)
	candEnums := extractEnumMap(candDoc)
	for _, en := range sortedMapKeys(baseEnums) {
		cVals := candEnums[en]
		for _, v := range sortedMapKeys(baseEnums[en]) {
			if !cVals[v] {
				res.Changes = append(res.Changes, SchemaChange{
					Severity:   "breaking",
					Kind:       "ENUM_VALUE_REMOVED",
					Coordinate: en + "." + v,
					Message:    fmt.Sprintf("Enum value %q.%q was removed.", en, v),
				})
			}
		}
		for _, v := range sortedMapKeys(cVals) {
			if !baseEnums[en][v] {
				res.Changes = append(res.Changes, SchemaChange{
					Severity:      "dangerous",
					Kind:          "ENUM_VALUE_ADDED",
					Coordinate:    en + "." + v,
					Message:       fmt.Sprintf("Enum value %q.%q was added; clients with exhaustive enum switches should handle unknown values.", en, v),
					FalsePositive: true,
					Hint:          "Ensure generated clients tolerate unknown enum values; safe to override if clients use default branches.",
				})
			}
		}
	}

	for _, ch := range res.Changes {
		switch ch.Severity {
		case "breaking":
			res.BreakingCount++
		case "dangerous":
			res.WarningCount++
		default:
			res.SafeCount++
		}
	}
	res.Passed = res.BreakingCount == 0
	return res, nil
}

// LintSchema runs opinionated GraphQL schema design lint rules (Relay pagination,
// naming conventions, @deprecated reasons) via graphql-go-tools/v2 AST.
func LintSchema(sdl, file string, requireRelayPagination bool) []output.Diagnostic {
	doc, diags := ParseDocument(sdl, file)
	if len(diags) > 0 {
		return diags
	}
	var out []output.Diagnostic

	for i := range doc.ObjectTypeDefinitions {
		tn := doc.ObjectTypeDefinitionNameString(i)
		if !strings.HasPrefix(tn, "_") && !isPascalCase(tn) {
			out = append(out, output.Diagnostic{
				File:       file,
				Coordinate: tn,
				Severity:   "error",
				Rule:       "naming-type-pascal-case",
				Message:    fmt.Sprintf("Type %q should use PascalCase.", tn),
				Hint:       "Rename type to PascalCase.",
			})
		}
		for _, fr := range doc.ObjectTypeDefinitions[i].FieldsDefinition.Refs {
			f := doc.FieldDefinitions[fr]
			fn := doc.FieldDefinitionNameString(fr)
			if !strings.HasPrefix(fn, "_") && !isCamelCase(fn) {
				out = append(out, output.Diagnostic{
					File:       file,
					Coordinate: tn + "." + fn,
					Severity:   "error",
					Rule:       "naming-field-camel-case",
					Message:    fmt.Sprintf("Field %q.%q should use camelCase.", tn, fn),
					Hint:       "Rename field to camelCase.",
				})
			}
			// @deprecated must include reason
			for _, dv := range DirectiveValues(doc, f.Directives.Refs, "deprecated") {
				if strings.TrimSpace(dv["reason"]) == "" {
					out = append(out, output.Diagnostic{
						File:       file,
						Coordinate: tn + "." + fn,
						Severity:   "warning",
						Rule:       "require-deprecation-reason",
						Message:    fmt.Sprintf("Deprecated field %q.%q is missing a `reason` argument.", tn, fn),
						Hint:       `Add @deprecated(reason: "Use <replacement> instead; scheduled removal YYYY-MM").`,
					})
				}
			}
			// Optional Relay cursor pagination check on Query list fields
			if requireRelayPagination && tn == "Query" {
				ts := TypeString(doc, f.Type)
				if strings.HasPrefix(ts, "[") {
					hasFirst := false
					hasAfter := false
					for _, ar := range f.ArgumentsDefinition.Refs {
						an := doc.InputValueDefinitionNameString(ar)
						if an == "first" || an == "last" {
							hasFirst = true
						}
						if an == "after" || an == "before" {
							hasAfter = true
						}
					}
					if !hasFirst || !hasAfter {
						out = append(out, output.Diagnostic{
							File:       file,
							Coordinate: tn + "." + fn,
							Severity:   "error",
							Rule:       "relay-cursor-pagination",
							Message:    fmt.Sprintf("Root list field %q.%q returns unbounded list %s without Relay cursor pagination (`first`/`after` + Connection type).", tn, fn, ts),
							Hint:       "Return a `<Entity>Connection` type with `edges`, `pageInfo`, and `first`/`after` cursor arguments.",
						})
					}
				}
			}
		}
	}

	for i := range doc.EnumTypeDefinitions {
		en := doc.EnumTypeDefinitionNameString(i)
		for _, vr := range doc.EnumTypeDefinitions[i].EnumValuesDefinition.Refs {
			vn := doc.EnumValueDefinitionNameString(vr)
			if !isScreamingSnake(vn) {
				out = append(out, output.Diagnostic{
					File:       file,
					Coordinate: en + "." + vn,
					Severity:   "warning",
					Rule:       "naming-enum-screaming-snake",
					Message:    fmt.Sprintf("Enum value %q.%q should use SCREAMING_SNAKE_CASE.", en, vn),
				})
			}
		}
	}
	return out
}

type diffArg struct {
	TypeStr    string
	Required   bool // NonNull and no default value
	HasDefault bool
	DefaultVal string
}

type diffField struct {
	TypeStr string
	Args    map[string]diffArg
}

func isSafeOutputTypeChange(baseT, candT string) bool {
	if baseT == candT {
		return true
	}
	// Output tightening: Nullable -> NonNull is safe for consumers (e.g. T -> T!, [T] -> [T!], [T] -> [T!]!)
	if strings.HasSuffix(candT, "!") && isSafeOutputTypeChange(baseT, strings.TrimSuffix(candT, "!")) {
		return true
	}
	if strings.HasPrefix(baseT, "[") && strings.HasSuffix(baseT, "]") &&
		strings.HasPrefix(candT, "[") && strings.HasSuffix(candT, "]") {
		return isSafeOutputTypeChange(baseT[1:len(baseT)-1], candT[1:len(candT)-1])
	}
	if strings.HasSuffix(baseT, "!") && strings.HasSuffix(candT, "!") {
		return isSafeOutputTypeChange(strings.TrimSuffix(baseT, "!"), strings.TrimSuffix(candT, "!"))
	}
	return false
}

func isSafeInputTypeChange(baseT, candT string) bool {
	// Input widening (contravariant): NonNull -> Nullable is safe for callers (dual of output tightening)
	return isSafeOutputTypeChange(candT, baseT)
}

func extractObjectFieldMap(doc *ast.Document) map[string]map[string]diffField {
	out := make(map[string]map[string]diffField)
	addFields := func(tn string, fieldRefs []int) {
		if out[tn] == nil {
			out[tn] = make(map[string]diffField)
		}
		for _, fr := range fieldRefs {
			f := doc.FieldDefinitions[fr]
			args := make(map[string]diffArg)
			for _, ar := range f.ArgumentsDefinition.Refs {
				iv := doc.InputValueDefinitions[ar]
				ts := TypeString(doc, iv.Type)
				dv := ""
				if iv.DefaultValue.IsDefined {
					dv = ValueString(doc, iv.DefaultValue.Value)
				}
				args[doc.InputValueDefinitionNameString(ar)] = diffArg{
					TypeStr:    ts,
					Required:   strings.HasSuffix(ts, "!") && !iv.DefaultValue.IsDefined,
					HasDefault: iv.DefaultValue.IsDefined,
					DefaultVal: dv,
				}
			}
			out[tn][doc.FieldDefinitionNameString(fr)] = diffField{
				TypeStr: TypeString(doc, f.Type),
				Args:    args,
			}
		}
	}
	for i := range doc.ObjectTypeDefinitions {
		addFields(doc.ObjectTypeDefinitionNameString(i), doc.ObjectTypeDefinitions[i].FieldsDefinition.Refs)
	}
	for i := range doc.ObjectTypeExtensions {
		addFields(doc.ObjectTypeExtensionNameString(i), doc.ObjectTypeExtensions[i].FieldsDefinition.Refs)
	}
	return out
}

func extractInputMap(doc *ast.Document) map[string]map[string]diffArg {
	out := make(map[string]map[string]diffArg)
	add := func(inName string, refs []int) {
		if out[inName] == nil {
			out[inName] = make(map[string]diffArg)
		}
		for _, r := range refs {
			iv := doc.InputValueDefinitions[r]
			ts := TypeString(doc, iv.Type)
			dv := ""
			if iv.DefaultValue.IsDefined {
				dv = ValueString(doc, iv.DefaultValue.Value)
			}
			out[inName][doc.InputValueDefinitionNameString(r)] = diffArg{
				TypeStr:    ts,
				Required:   strings.HasSuffix(ts, "!") && !iv.DefaultValue.IsDefined,
				HasDefault: iv.DefaultValue.IsDefined,
				DefaultVal: dv,
			}
		}
	}
	for i := range doc.InputObjectTypeDefinitions {
		add(doc.InputObjectTypeDefinitionNameString(i), doc.InputObjectTypeDefinitions[i].InputFieldsDefinition.Refs)
	}
	for i := range doc.InputObjectTypeExtensions {
		add(doc.InputObjectTypeExtensionNameString(i), doc.InputObjectTypeExtensions[i].InputFieldsDefinition.Refs)
	}
	return out
}

func extractInterfaceMap(doc *ast.Document) map[string]map[string]string {
	out := make(map[string]map[string]string)
	for i := range doc.InterfaceTypeDefinitions {
		inf := doc.InterfaceTypeDefinitionNameString(i)
		out[inf] = make(map[string]string)
		for _, fr := range doc.InterfaceTypeDefinitions[i].FieldsDefinition.Refs {
			out[inf][doc.FieldDefinitionNameString(fr)] = TypeString(doc, doc.FieldDefinitions[fr].Type)
		}
	}
	return out
}

func extractUnionMap(doc *ast.Document) map[string]map[string]bool {
	out := make(map[string]map[string]bool)
	for i := range doc.UnionTypeDefinitions {
		un := doc.UnionTypeDefinitionNameString(i)
		out[un] = make(map[string]bool)
		for _, mr := range doc.UnionTypeDefinitions[i].UnionMemberTypes.Refs {
			out[un][NamedTypeOf(doc, mr)] = true
		}
	}
	return out
}

func extractObjectImplementsMap(doc *ast.Document) map[string]map[string]bool {
	out := make(map[string]map[string]bool)
	add := func(tn string, refs []int) {
		if len(refs) == 0 {
			return
		}
		if out[tn] == nil {
			out[tn] = make(map[string]bool)
		}
		for _, r := range refs {
			out[tn][NamedTypeOf(doc, r)] = true
		}
	}
	for i := range doc.ObjectTypeDefinitions {
		add(doc.ObjectTypeDefinitionNameString(i), doc.ObjectTypeDefinitions[i].ImplementsInterfaces.Refs)
	}
	for i := range doc.ObjectTypeExtensions {
		add(doc.ObjectTypeExtensionNameString(i), doc.ObjectTypeExtensions[i].ImplementsInterfaces.Refs)
	}
	return out
}

func extractScalarSet(doc *ast.Document) map[string]bool {
	out := make(map[string]bool)
	for i := range doc.ScalarTypeDefinitions {
		out[doc.ScalarTypeDefinitionNameString(i)] = true
	}
	return out
}

func extractEnumMap(doc *ast.Document) map[string]map[string]bool {
	out := make(map[string]map[string]bool)
	for i := range doc.EnumTypeDefinitions {
		en := doc.EnumTypeDefinitionNameString(i)
		out[en] = make(map[string]bool)
		for _, vr := range doc.EnumTypeDefinitions[i].EnumValuesDefinition.Refs {
			out[en][doc.EnumValueDefinitionNameString(vr)] = true
		}
	}
	return out
}

func isPascalCase(s string) bool {
	if s == "" {
		return false
	}
	r := []rune(s)
	return unicode.IsUpper(r[0]) && !strings.Contains(s, "_")
}

func isCamelCase(s string) bool {
	if s == "" {
		return false
	}
	r := []rune(s)
	return unicode.IsLower(r[0]) && !strings.Contains(s, "_")
}

func isScreamingSnake(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if unicode.IsLower(r) {
			return false
		}
	}
	return true
}
