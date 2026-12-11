package gql

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/wundergraph/graphql-go-tools/v2/pkg/ast"
	"github.com/wundergraph/graphql-go-tools/v2/pkg/astparser"
	"github.com/wundergraph/graphql-go-tools/v2/pkg/astprinter"
	"github.com/wundergraph/graphql-go-tools/v2/pkg/asttransform"
	"github.com/wundergraph/graphql-go-tools/v2/pkg/operationreport"

	"github.com/wundergraph/skills/cli/internal/output"
)

// SubgraphInput holds one subgraph's name, source path, routing URL, and raw SDL.
type SubgraphInput struct {
	Name       string `json:"name"`
	Path       string `json:"path,omitempty"`
	RoutingURL string `json:"routingUrl,omitempty"`
	SDL        string `json:"sdl"`
}

// ParseDocument parses a GraphQL SDL or operation string via graphql-go-tools/v2.
func ParseDocument(sdl, file string) (*ast.Document, []output.Diagnostic) {
	doc, report := astparser.ParseGraphqlDocumentString(sdl)
	if report.HasErrors() {
		return &doc, ReportToDiagnostics(&report, file, "")
	}
	return &doc, nil
}

// ParseAndMergeSchema parses a GraphQL schema SDL and merges built-in scalar &
// introspection definitions so graphql-go-tools/v2 validators work cleanly.
func ParseAndMergeSchema(sdl, file string) (*ast.Document, []output.Diagnostic) {
	doc, diags := ParseDocument(sdl, file)
	if len(diags) > 0 {
		return doc, diags
	}
	if err := asttransform.MergeDefinitionWithBaseSchema(doc); err != nil {
		if rep, ok := err.(*operationreport.Report); ok {
			return doc, ReportToDiagnostics(rep, file, "")
		}
		return doc, []output.Diagnostic{{
			File:     file,
			Severity: "error",
			Rule:     "schema-base-merge",
			Message:  err.Error(),
		}}
	}
	return doc, nil
}

// PrintDocument renders an AST document cleanly.
func PrintDocument(doc *ast.Document) (string, error) {
	return astprinter.PrintStringIndent(doc, "  ")
}

// MinifyDocument parses and prints compact canonical GraphQL via graphql-go-tools/v2.
func MinifyDocument(raw string) (string, error) {
	doc, report := astparser.ParseGraphqlDocumentString(raw)
	if report.HasErrors() {
		return "", &report
	}
	return astprinter.PrintString(&doc)
}

// ReportToDiagnostics converts graphql-go-tools operationreport errors into CLI Diagnostics.
func ReportToDiagnostics(rep *operationreport.Report, file, subgraph string) []output.Diagnostic {
	if rep == nil || !rep.HasErrors() {
		return nil
	}
	var out []output.Diagnostic
	for _, ee := range rep.ExternalErrors {
		line, col := 0, 0
		if len(ee.Locations) > 0 {
			line = int(ee.Locations[0].Line)
			col = int(ee.Locations[0].Column)
		}
		out = append(out, output.Diagnostic{
			File:     file,
			Line:     line,
			Column:   col,
			Subgraph: subgraph,
			Severity: "error",
			Rule:     "graphql-spec",
			Message:  ee.Message,
		})
	}
	for _, ie := range rep.InternalErrors {
		out = append(out, output.Diagnostic{
			File:     file,
			Subgraph: subgraph,
			Severity: "error",
			Rule:     "graphql-internal",
			Message:  ie.Error(),
		})
	}
	return out
}

// LoadSubgraphsFromDir loads all *.graphql / *.gql files from a directory or
// explicit name=path specs, applying optional name=path overrides.
func LoadSubgraphsFromDir(dir string, explicit []string, overrides []string) ([]SubgraphInput, error) {
	byName := make(map[string]SubgraphInput)

	if dir != "" {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, fmt.Errorf("read subgraphs dir %q: %w", dir, err)
		}
		for _, e := range entries {
			if e.IsDir() {
				// Support subgraphs/<name>/schema.graphql convention as well.
				cand := filepath.Join(dir, e.Name(), "schema.graphql")
				if raw, err := os.ReadFile(cand); err == nil {
					byName[e.Name()] = SubgraphInput{Name: e.Name(), Path: cand, SDL: string(raw)}
				}
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext != ".graphql" && ext != ".gql" {
				continue
			}
			name := strings.TrimSuffix(e.Name(), ext)
			p := filepath.Join(dir, e.Name())
			raw, err := os.ReadFile(p)
			if err != nil {
				return nil, err
			}
			byName[name] = SubgraphInput{Name: name, Path: p, SDL: string(raw)}
		}
	}

	for _, spec := range explicit {
		name, p, err := parseSubgraphSpec(spec)
		if err != nil {
			return nil, err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("read subgraph %q (%s): %w", name, p, err)
		}
		byName[name] = SubgraphInput{Name: name, Path: p, SDL: string(raw)}
	}

	for _, ov := range overrides {
		name, p, err := parseSubgraphSpec(ov)
		if err != nil {
			return nil, err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("read override subgraph %q (%s): %w", name, p, err)
		}
		byName[name] = SubgraphInput{Name: name, Path: p, SDL: string(raw)}
	}

	names := make([]string, 0, len(byName))
	for n := range byName {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]SubgraphInput, 0, len(names))
	for _, n := range names {
		out = append(out, byName[n])
	}
	return out, nil
}

func parseSubgraphSpec(spec string) (string, string, error) {
	if idx := strings.IndexByte(spec, '='); idx > 0 {
		return strings.TrimSpace(spec[:idx]), strings.TrimSpace(spec[idx+1:]), nil
	}
	p := strings.TrimSpace(spec)
	if p == "" {
		return "", "", fmt.Errorf("empty subgraph path")
	}
	base := filepath.Base(p)
	ext := filepath.Ext(base)
	name := strings.TrimSuffix(base, ext)
	if name == "schema" {
		name = filepath.Base(filepath.Dir(p))
	}
	return name, p, nil
}

// TypeString renders a graphql-go-tools ast.Type ref (e.g., "[String!]!").
func TypeString(doc *ast.Document, typeRef int) string {
	if typeRef < 0 || typeRef >= len(doc.Types) {
		return ""
	}
	t := doc.Types[typeRef]
	switch t.TypeKind {
	case ast.TypeKindNamed:
		return doc.Input.ByteSliceString(t.Name)
	case ast.TypeKindList:
		return "[" + TypeString(doc, t.OfType) + "]"
	case ast.TypeKindNonNull:
		return TypeString(doc, t.OfType) + "!"
	default:
		return ""
	}
}

// NamedTypeOf unwraps List / NonNull wrappers to return the core GraphQL type name.
func NamedTypeOf(doc *ast.Document, typeRef int) string {
	for typeRef >= 0 && typeRef < len(doc.Types) {
		t := doc.Types[typeRef]
		if t.TypeKind == ast.TypeKindNamed {
			return doc.Input.ByteSliceString(t.Name)
		}
		typeRef = t.OfType
	}
	return ""
}

// IsListOfNullable returns true if type is [X] or [X]! where X is nullable (not [X!]).
func IsListOfNullable(doc *ast.Document, typeRef int) bool {
	if typeRef < 0 || typeRef >= len(doc.Types) {
		return false
	}
	t := doc.Types[typeRef]
	if t.TypeKind == ast.TypeKindNonNull {
		t = doc.Types[t.OfType]
	}
	if t.TypeKind != ast.TypeKindList {
		return false
	}
	elem := doc.Types[t.OfType]
	return elem.TypeKind != ast.TypeKindNonNull
}

// DirectiveArgs extracts directive arguments as a map of argName -> raw string value.
func DirectiveArgs(doc *ast.Document, dirRef int) map[string]string {
	out := make(map[string]string)
	if dirRef < 0 || dirRef >= len(doc.Directives) {
		return out
	}
	d := doc.Directives[dirRef]
	if !d.HasArguments {
		return out
	}
	for _, argRef := range d.Arguments.Refs {
		name := doc.ArgumentNameString(argRef)
		val := doc.ArgumentValue(argRef)
		out[name] = valueToString(doc, val)
	}
	return out
}

// ValueString formats a GraphQL AST value as valid GraphQL SDL literal syntax.
func ValueString(doc *ast.Document, v ast.Value) string {
	switch v.Kind {
	case ast.ValueKindString:
		return fmt.Sprintf("%q", doc.StringValueContentString(v.Ref))
	case ast.ValueKindEnum:
		return doc.EnumValueNameString(v.Ref)
	case ast.ValueKindBoolean:
		if doc.BooleanValue(v.Ref) {
			return "true"
		}
		return "false"
	case ast.ValueKindInteger:
		return doc.Input.ByteSliceString(doc.IntValues[v.Ref].Raw)
	case ast.ValueKindFloat:
		return doc.Input.ByteSliceString(doc.FloatValues[v.Ref].Raw)
	case ast.ValueKindNull:
		return "null"
	case ast.ValueKindList:
		var parts []string
		for _, r := range doc.ListValues[v.Ref].Refs {
			parts = append(parts, ValueString(doc, doc.Values[r]))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case ast.ValueKindObject:
		var parts []string
		for _, fr := range doc.ObjectValues[v.Ref].Refs {
			of := doc.ObjectFields[fr]
			parts = append(parts, fmt.Sprintf("%s: %s", doc.Input.ByteSliceString(of.Name), ValueString(doc, of.Value)))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	default:
		return ""
	}
}

func valueToString(doc *ast.Document, v ast.Value) string {
	switch v.Kind {
	case ast.ValueKindString:
		return doc.StringValueContentString(v.Ref)
	case ast.ValueKindEnum:
		return doc.EnumValueNameString(v.Ref)
	case ast.ValueKindBoolean:
		if doc.BooleanValue(v.Ref) {
			return "true"
		}
		return "false"
	case ast.ValueKindInteger:
		return doc.Input.ByteSliceString(doc.IntValues[v.Ref].Raw)
	case ast.ValueKindFloat:
		return doc.Input.ByteSliceString(doc.FloatValues[v.Ref].Raw)
	case ast.ValueKindList:
		var parts []string
		for _, r := range doc.ListValues[v.Ref].Refs {
			parts = append(parts, valueToString(doc, doc.Values[r]))
		}
		return strings.Join(parts, ",")
	default:
		return ""
	}
}

// HasDirective checks if a directive slice contains name (without leading '@').
func HasDirective(doc *ast.Document, refs []int, name string) bool {
	for _, ref := range refs {
		if doc.DirectiveNameString(ref) == name {
			return true
		}
	}
	return false
}

// DirectiveValues returns all matching directives' argument maps for name.
func DirectiveValues(doc *ast.Document, refs []int, name string) []map[string]string {
	var out []map[string]string
	for _, ref := range refs {
		if doc.DirectiveNameString(ref) == name {
			out = append(out, DirectiveArgs(doc, ref))
		}
	}
	return out
}

// IsBuiltinScalar reports whether name is a standard GraphQL scalar.
func IsBuiltinScalar(name string) bool {
	switch name {
	case "String", "Int", "Float", "Boolean", "ID":
		return true
	default:
		return false
	}
}
