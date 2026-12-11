package gql

import (
	"fmt"
	"sort"
	"strings"

	"github.com/wundergraph/graphql-go-tools/v2/pkg/ast"

	"github.com/wundergraph/skills/cli/internal/output"
)

type ComposeOptions struct {
	IncludeTags     []string
	ExcludeTags     []string
	DeleteSubgraph  string
	StrictFedChecks bool
}

type FieldOwnership struct {
	TypeName     string   `json:"type"`
	FieldName    string   `json:"field"`
	FieldType    string   `json:"fieldType"`
	Subgraphs    []string `json:"subgraphs"`
	Shareable    bool     `json:"shareable,omitempty"`
	Override     string   `json:"overrideFrom,omitempty"`
	Requires     string   `json:"requires,omitempty"`
	Provides     string   `json:"provides,omitempty"`
	ExternalIn   []string `json:"externalIn,omitempty"`
	Tags         []string `json:"tags,omitempty"`
	Inaccessible bool     `json:"inaccessible,omitempty"`
}

type EntityInfo struct {
	TypeName  string              `json:"type"`
	Subgraphs []string            `json:"subgraphs"`
	Keys      map[string][]string `json:"keys"` // subgraph -> list of key fieldsets
}

type ComposeResult struct {
	Composed          bool                `json:"composed"`
	Subgraphs         []string            `json:"subgraphs"`
	FederationVersion map[string]string   `json:"federationVersion"` // subgraph -> "v1"|"v2"
	Entities          []EntityInfo        `json:"entities"`
	Ownership         []FieldOwnership    `json:"ownership,omitempty"`
	SupergraphSDL     string              `json:"supergraphSdl,omitempty"`
	ClientSDL         string              `json:"clientSdl,omitempty"`
	Diagnostics       []output.Diagnostic `json:"diagnostics"`
	Warnings          []output.Diagnostic `json:"warnings,omitempty"`
	ExcludedFields    []string            `json:"excludedFields,omitempty"`
}

type sgField struct {
	Subgraph       string
	File           string
	Name           string
	TypeStr        string
	NamedType      string
	ArgsSig        string
	Shareable      bool
	External       bool
	Inaccessible   bool
	OverrideFrom   string
	Requires       string
	Provides       string
	Tags           []string
	IsNullableList bool
}

type sgObject struct {
	Subgraph        string
	File            string
	Name            string
	IsExt           bool
	Shareable       bool
	Inaccessible    bool
	InterfaceObject bool
	Implements      []string
	Keys            []string
	Tags            []string
	Fields          map[string]*sgField
}

type sgInput struct {
	Subgraph string
	File     string
	Name     string
	Fields   map[string]sgInputField
}

type sgInputField struct {
	Name      string
	TypeStr   string
	Mandatory bool
}

type sgEnum struct {
	Subgraph string
	Name     string
	Values   []string
}

// ComposeSubgraphs parses all subgraphs using graphql-go-tools/v2, validates
// Federation v1/v2 composition rules, applies optional tag contracts or
// subgraph deletion checks, and produces composed supergraph and client SDL.
func ComposeSubgraphs(inputs []SubgraphInput, opts ComposeOptions) ComposeResult {
	res := ComposeResult{
		FederationVersion: make(map[string]string),
		Diagnostics:       []output.Diagnostic{},
		Warnings:          []output.Diagnostic{},
	}

	var active []SubgraphInput
	for _, in := range inputs {
		if opts.DeleteSubgraph != "" && in.Name == opts.DeleteSubgraph {
			continue
		}
		active = append(active, in)
		res.Subgraphs = append(res.Subgraphs, in.Name)
	}
	if len(active) == 0 {
		res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
			Severity: "error",
			Rule:     "no-subgraphs",
			Message:  "No subgraphs provided for composition.",
			Hint:     "Pass --dir <subgraphs-dir> or --subgraph name=path.graphql.",
		})
		return res
	}

	allObjects := make(map[string][]*sgObject) // typeName -> per-subgraph definitions
	allInputs := make(map[string][]*sgInput)
	allEnums := make(map[string][]*sgEnum)
	allScalars := make(map[string]bool)
	allInterfaces := make(map[string]map[string]string)      // iface -> field -> type
	entityInterfaces := make(map[string]map[string][]string) // iface -> sg -> keys
	allUnions := make(map[string]map[string]bool)            // union -> member -> true
	entityKeys := make(map[string]map[string][]string)       // type -> sg -> keys

	for _, sg := range active {
		doc, parseDiags := ParseDocument(sg.SDL, sg.Path)
		if len(parseDiags) > 0 {
			for i := range parseDiags {
				parseDiags[i].Subgraph = sg.Name
			}
			res.Diagnostics = append(res.Diagnostics, parseDiags...)
			continue
		}
		if len(doc.OperationDefinitions) > 0 || len(doc.FragmentDefinitions) > 0 {
			res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
				File:     sg.Path,
				Subgraph: sg.Name,
				Severity: "error",
				Rule:     "FED_NOT_A_SCHEMA_DOCUMENT",
				Message:  fmt.Sprintf("Subgraph %q contains executable operation or fragment definitions instead of a GraphQL schema SDL.", sg.Name),
				Hint:     "Pass subgraph schema SDL files (.graphql) to `router compose`, not client operations.",
			})
			continue
		}

		// Detect Federation v1 vs v2 activation, including the subtle unused-@shareable trap!
		fedVer, versionDiags := detectFedVersion(doc, sg)
		res.FederationVersion[sg.Name] = fedVer
		for _, d := range versionDiags {
			if d.Severity == "error" {
				res.Diagnostics = append(res.Diagnostics, d)
			} else {
				res.Warnings = append(res.Warnings, d)
			}
		}

		// Extract scalars
		for i := range doc.ScalarTypeDefinitions {
			name := doc.ScalarTypeDefinitionNameString(i)
			if !strings.HasPrefix(name, "_") && !IsBuiltinScalar(name) {
				allScalars[name] = true
			}
		}

		// Extract enums
		for i := range doc.EnumTypeDefinitions {
			name := doc.EnumTypeDefinitionNameString(i)
			se := &sgEnum{Subgraph: sg.Name, Name: name}
			for _, vref := range doc.EnumTypeDefinitions[i].EnumValuesDefinition.Refs {
				se.Values = append(se.Values, doc.EnumValueDefinitionNameString(vref))
			}
			allEnums[name] = append(allEnums[name], se)
		}

		// Extract unions
		for i := range doc.UnionTypeDefinitions {
			name := doc.UnionTypeDefinitionNameString(i)
			if allUnions[name] == nil {
				allUnions[name] = make(map[string]bool)
			}
			for _, mref := range doc.UnionTypeDefinitions[i].UnionMemberTypes.Refs {
				allUnions[name][NamedTypeOf(doc, mref)] = true
			}
		}

		// Extract interfaces (including @key entity interfaces)
		for i := range doc.InterfaceTypeDefinitions {
			idef := doc.InterfaceTypeDefinitions[i]
			name := doc.InterfaceTypeDefinitionNameString(i)
			if allInterfaces[name] == nil {
				allInterfaces[name] = make(map[string]string)
			}
			for _, fref := range idef.FieldsDefinition.Refs {
				fn := doc.FieldDefinitionNameString(fref)
				allInterfaces[name][fn] = TypeString(doc, doc.FieldDefinitions[fref].Type)
			}
			for _, kv := range DirectiveValues(doc, idef.Directives.Refs, "key") {
				if f := strings.TrimSpace(kv["fields"]); f != "" {
					if entityInterfaces[name] == nil {
						entityInterfaces[name] = make(map[string][]string)
					}
					entityInterfaces[name][sg.Name] = append(entityInterfaces[name][sg.Name], f)
					if entityKeys[name] == nil {
						entityKeys[name] = make(map[string][]string)
					}
					entityKeys[name][sg.Name] = append(entityKeys[name][sg.Name], f)
				}
			}
		}

		// Extract inputs
		for i := range doc.InputObjectTypeDefinitions {
			name := doc.InputObjectTypeDefinitionNameString(i)
			si := &sgInput{Subgraph: sg.Name, File: sg.Path, Name: name, Fields: make(map[string]sgInputField)}
			for _, ivRef := range doc.InputObjectTypeDefinitions[i].InputFieldsDefinition.Refs {
				fn := doc.InputValueDefinitionNameString(ivRef)
				ts := TypeString(doc, doc.InputValueDefinitions[ivRef].Type)
				si.Fields[fn] = sgInputField{Name: fn, TypeStr: ts, Mandatory: strings.HasSuffix(ts, "!")}
			}
			allInputs[name] = append(allInputs[name], si)
		}

		// Extract objects + extensions
		extractObj := func(name string, isExt bool, dirRefs, fieldRefs, implRefs []int) {
			if strings.HasPrefix(name, "_") {
				return
			}
			var impls []string
			for _, ir := range implRefs {
				impls = append(impls, NamedTypeOf(doc, ir))
			}
			obj := &sgObject{
				Subgraph:        sg.Name,
				File:            sg.Path,
				Name:            name,
				IsExt:           isExt,
				Shareable:       HasDirective(doc, dirRefs, "shareable"),
				Inaccessible:    HasDirective(doc, dirRefs, "inaccessible"),
				InterfaceObject: HasDirective(doc, dirRefs, "interfaceObject"),
				Implements:      impls,
				Fields:          make(map[string]*sgField),
			}
			for _, kv := range DirectiveValues(doc, dirRefs, "key") {
				if f := strings.TrimSpace(kv["fields"]); f != "" {
					obj.Keys = append(obj.Keys, f)
					if entityKeys[name] == nil {
						entityKeys[name] = make(map[string][]string)
					}
					entityKeys[name][sg.Name] = append(entityKeys[name][sg.Name], f)
				}
			}
			for _, tv := range DirectiveValues(doc, dirRefs, "tag") {
				if t := strings.TrimSpace(tv["name"]); t != "" {
					obj.Tags = append(obj.Tags, t)
				}
			}
			for _, fref := range fieldRefs {
				fn := doc.FieldDefinitionNameString(fref)
				fdef := doc.FieldDefinitions[fref]
				fdirs := fdef.Directives.Refs
				var ftags []string
				for _, tv := range DirectiveValues(doc, fdirs, "tag") {
					if t := strings.TrimSpace(tv["name"]); t != "" {
						ftags = append(ftags, t)
					}
				}
				overrideFrom := ""
				if ovs := DirectiveValues(doc, fdirs, "override"); len(ovs) > 0 {
					overrideFrom = strings.TrimSpace(ovs[0]["from"])
				}
				requires := ""
				if reqs := DirectiveValues(doc, fdirs, "requires"); len(reqs) > 0 {
					requires = strings.TrimSpace(reqs[0]["fields"])
				}
				provides := ""
				if provs := DirectiveValues(doc, fdirs, "provides"); len(provs) > 0 {
					provides = strings.TrimSpace(provs[0]["fields"])
				}
				obj.Fields[fn] = &sgField{
					Subgraph:       sg.Name,
					File:           sg.Path,
					Name:           fn,
					TypeStr:        TypeString(doc, fdef.Type),
					NamedType:      NamedTypeOf(doc, fdef.Type),
					ArgsSig:        formatFieldArgs(doc, fdef),
					Shareable:      obj.Shareable || HasDirective(doc, fdirs, "shareable"),
					External:       HasDirective(doc, fdirs, "external"),
					Inaccessible:   HasDirective(doc, fdirs, "inaccessible"),
					OverrideFrom:   overrideFrom,
					Requires:       requires,
					Provides:       provides,
					Tags:           ftags,
					IsNullableList: IsListOfNullable(doc, fdef.Type),
				}
			}
			allObjects[name] = append(allObjects[name], obj)
		}

		for i := range doc.ObjectTypeDefinitions {
			o := doc.ObjectTypeDefinitions[i]
			extractObj(doc.ObjectTypeDefinitionNameString(i), false, o.Directives.Refs, o.FieldsDefinition.Refs, o.ImplementsInterfaces.Refs)
		}
		for i := range doc.ObjectTypeExtensions {
			o := doc.ObjectTypeExtensions[i]
			extractObj(doc.ObjectTypeExtensionNameString(i), true, o.Directives.Refs, o.FieldsDefinition.Refs, o.ImplementsInterfaces.Refs)
		}
	}

	// Validate & propagate Federation v2.3+ @interfaceObject definitions
	interfaceObjTypes := make(map[string]bool)
	for typeName, defs := range allObjects {
		_, isIface := allInterfaces[typeName]
		for _, obj := range defs {
			if obj.InterfaceObject {
				interfaceObjTypes[typeName] = true
				if !isIface || len(entityInterfaces[typeName]) == 0 {
					res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
						File:       obj.File,
						Subgraph:   obj.Subgraph,
						Coordinate: typeName,
						Severity:   "error",
						Rule:       "FED_INTERFACE_OBJECT_WITHOUT_ENTITY_INTERFACE",
						Message:    fmt.Sprintf("Type %q is annotated @interfaceObject in subgraph %q, but no other subgraph defines `interface %s @key(...)`.", typeName, obj.Subgraph, typeName),
						Hint:       fmt.Sprintf("Define `interface %s @key(fields: \"id\")` in the owning subgraph before extending it with @interfaceObject.", typeName),
					})
				}
				if len(obj.Keys) == 0 {
					res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
						File:       obj.File,
						Subgraph:   obj.Subgraph,
						Coordinate: typeName,
						Severity:   "error",
						Rule:       "FED_INTERFACE_OBJECT_MISSING_KEY",
						Message:    fmt.Sprintf("@interfaceObject type %q in subgraph %q must declare at least one @key(fields: ...).", typeName, obj.Subgraph),
						Hint:       fmt.Sprintf("Add `@key(fields: \"id\")` matching the entity interface %q.", typeName),
					})
				}
				// Propagate @interfaceObject fields onto the interface definition and all implementing concrete types
				if isIface {
					for fn, f := range obj.Fields {
						if _, exists := allInterfaces[typeName][fn]; !exists {
							allInterfaces[typeName][fn] = f.TypeStr
						}
						if !f.External && !isFieldPartOfAnyKey(entityKeys[typeName], fn) {
							res.Ownership = append(res.Ownership, FieldOwnership{
								TypeName:     typeName,
								FieldName:    fn,
								FieldType:    f.TypeStr,
								Subgraphs:    []string{obj.Subgraph},
								Shareable:    f.Shareable,
								Requires:     f.Requires,
								Provides:     f.Provides,
								Tags:         f.Tags,
								Inaccessible: f.Inaccessible,
							})
							// Propagate onto every concrete object implementing this interface
							for _, concDefs := range allObjects {
								for _, conc := range concDefs {
									if conc.Name == typeName || conc.InterfaceObject {
										continue
									}
									implementsIface := false
									for _, im := range conc.Implements {
										if im == typeName {
											implementsIface = true
											break
										}
									}
									if implementsIface {
										if _, already := conc.Fields[fn]; !already {
											copied := *f
											conc.Fields[fn] = &copied
										}
									}
								}
							}
						}
					}
				}
			} else if isIface {
				interfaceObjTypes[typeName] = true
				res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
					File:       obj.File,
					Subgraph:   obj.Subgraph,
					Coordinate: typeName,
					Severity:   "error",
					Rule:       "FED_INTERFACE_OBJECT_MISSING_DIRECTIVE",
					Message:    fmt.Sprintf("Subgraph %q defines `type %s` where another subgraph defines `interface %s`; missing @interfaceObject directive.", obj.Subgraph, typeName, typeName),
					Hint:       fmt.Sprintf("Import `@interfaceObject` from Federation v2.3+ `@link` and annotate `type %s @key(fields: \"id\") @interfaceObject`.", typeName),
				})
			}
		}
	}

	// Build entity index
	entitySet := make(map[string]bool)
	for typeName, bySG := range entityKeys {
		entitySet[typeName] = true
		var sgs []string
		for sg := range bySG {
			sgs = append(sgs, sg)
		}
		sort.Strings(sgs)
		res.Entities = append(res.Entities, EntityInfo{
			TypeName:  typeName,
			Subgraphs: sgs,
			Keys:      bySG,
		})
	}
	sort.Slice(res.Entities, func(i, j int) bool { return res.Entities[i].TypeName < res.Entities[j].TypeName })

	// Validate @key, @requires, @provides, shareability, type compatibility, and nullability
	typeNames := sortedMapKeys(allObjects)
	var composedObjects []string
	var clientObjects []string

	for _, typeName := range typeNames {
		if interfaceObjTypes[typeName] {
			continue
		}
		defs := allObjects[typeName]
		isRoot := typeName == "Query" || typeName == "Mutation" || typeName == "Subscription"

		// Validate @key fields exist on each entity subgraph
		for _, obj := range defs {
			for _, keySpec := range obj.Keys {
				for _, kf := range parseFieldSetTopLevel(keySpec) {
					if _, ok := obj.Fields[kf]; !ok {
						res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
							File:       obj.File,
							Subgraph:   obj.Subgraph,
							Coordinate: typeName + "." + kf,
							Severity:   "error",
							Rule:       "FED_UNRESOLVED_KEY_FIELD",
							Message:    fmt.Sprintf("Entity %q declares @key(fields: %q) in subgraph %q, but field %q is not defined on %q.", typeName, keySpec, obj.Subgraph, kf, typeName),
							Hint:       fmt.Sprintf("Add field %q to type %q in subgraph %q or update the @key fieldset.", kf, typeName, obj.Subgraph),
						})
					}
				}
			}
			// Validate @requires references @external fields on the same type (and nested object fields) in this subgraph
			for _, f := range obj.Fields {
				if f.Requires != "" {
					for _, rf := range parseFieldSetTopLevel(f.Requires) {
						target, ok := obj.Fields[rf]
						if !ok || !target.External {
							res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
								File:       obj.File,
								Subgraph:   obj.Subgraph,
								Coordinate: typeName + "." + f.Name,
								Severity:   "error",
								Rule:       "FED_REQUIRES_MISSING_EXTERNAL",
								Message:    fmt.Sprintf("Field %q.%q has @requires(fields: %q) in subgraph %q, but %q is not declared @external on %q.", typeName, f.Name, f.Requires, obj.Subgraph, rf, typeName),
								Hint:       fmt.Sprintf("Declare `%s` with @external on type %s in subgraph %s.", rf, typeName, obj.Subgraph),
							})
						}
					}
					for parentField, nestedFields := range parseFieldSetNested(f.Requires) {
						target, ok := obj.Fields[parentField]
						if !ok {
							continue
						}
						nestedType := target.NamedType
						var nestedObj *sgObject
						for _, cand := range allObjects[nestedType] {
							if cand.Subgraph == obj.Subgraph {
								nestedObj = cand
								break
							}
						}
						for _, nf := range nestedFields {
							if nestedObj == nil || nestedObj.Fields[nf] == nil || !nestedObj.Fields[nf].External {
								res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
									File:       obj.File,
									Subgraph:   obj.Subgraph,
									Coordinate: typeName + "." + f.Name,
									Severity:   "error",
									Rule:       "FED_REQUIRES_MISSING_EXTERNAL",
									Message:    fmt.Sprintf("Field %q.%q has @requires(fields: %q) referencing nested field %q.%q in subgraph %q, which is not declared @external.", typeName, f.Name, f.Requires, nestedType, nf, obj.Subgraph),
									Hint:       fmt.Sprintf("Declare `%s` with @external on type %s in subgraph %s.", nf, nestedType, obj.Subgraph),
								})
							}
						}
					}
				}
				// Validate @provides references fields declared @external on the return entity in this subgraph
				if f.Provides != "" {
					retType := f.NamedType
					var retObj *sgObject
					for _, cand := range allObjects[retType] {
						if cand.Subgraph == obj.Subgraph {
							retObj = cand
							break
						}
					}
					for _, pf := range parseFieldSetTopLevel(f.Provides) {
						if retObj == nil || retObj.Fields[pf] == nil {
							res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
								File:       obj.File,
								Subgraph:   obj.Subgraph,
								Coordinate: typeName + "." + f.Name,
								Severity:   "error",
								Rule:       "FED_PROVIDES_SIBLING_ERROR",
								Message:    fmt.Sprintf("Field %q.%q has @provides(fields: %q) targeting %q, but %q is not defined on %q in subgraph %q.", typeName, f.Name, f.Provides, retType, pf, retType, obj.Subgraph),
								Hint:       fmt.Sprintf("Declare %q with @external on %q in subgraph %q, or ensure sibling subgraphs mark it resolvable.", pf, retType, obj.Subgraph),
							})
						} else if !retObj.Fields[pf].External {
							res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
								File:       obj.File,
								Subgraph:   obj.Subgraph,
								Coordinate: typeName + "." + f.Name,
								Severity:   "error",
								Rule:       "FED_PROVIDES_SIBLING_ERROR",
								Message:    fmt.Sprintf("@provides(fields: %q) on %q.%q references %q.%q which is not marked @external in subgraph %q.", f.Provides, typeName, f.Name, retType, pf, obj.Subgraph),
								Hint:       fmt.Sprintf("Mark %q.%q as @external in subgraph %q (and @shareable on the canonical owner if resolved from multiple subgraphs).", retType, pf, obj.Subgraph),
							})
						}
					}
				}
				// Warn on nullable entity list items (missing entity returns partial nulls instead of bubbling null)
				if f.IsNullableList && entitySet[f.NamedType] {
					res.Warnings = append(res.Warnings, output.Diagnostic{
						File:       obj.File,
						Subgraph:   obj.Subgraph,
						Coordinate: typeName + "." + f.Name,
						Severity:   "warning",
						Rule:       "FED_ENTITY_NULL_BUBBLE_RISK",
						Message:    fmt.Sprintf("Field %q.%q returns %s where %q is a federated entity. Missing entity representations will produce objects with null fields instead of bubbling null.", typeName, f.Name, f.TypeStr, f.NamedType),
						Hint:       fmt.Sprintf("If missing entities should bubble null cleanly, consider making list items non-null or wrapping in a nullable result type."),
					})
				}
			}
		}

		// Merge fields across subgraphs
		fieldMap := make(map[string][]*sgField)
		for _, obj := range defs {
			for fn, f := range obj.Fields {
				fieldMap[fn] = append(fieldMap[fn], f)
			}
		}
		fieldNames := sortedMapKeys(fieldMap)

		var superFields []string
		var clientFields []string

		for _, fn := range fieldNames {
			fdefs := fieldMap[fn]
			// Check incompatible field types across subgraphs
			baseType := fdefs[0].TypeStr
			baseArgs := fdefs[0].ArgsSig
			for _, fd := range fdefs[1:] {
				if fd.TypeStr != baseType {
					res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
						File:       fd.File,
						Subgraph:   fd.Subgraph,
						Coordinate: typeName + "." + fn,
						Severity:   "error",
						Rule:       "FED_INCOMPATIBLE_FIELD_TYPE",
						Message:    fmt.Sprintf("Field %q.%q has incompatible types across subgraphs: %q in %q vs %q in %q.", typeName, fn, baseType, fdefs[0].Subgraph, fd.TypeStr, fd.Subgraph),
						Hint:       "Align the field type and nullability identically across all participating subgraphs.",
					})
				}
				if fd.ArgsSig != baseArgs {
					res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
						File:       fd.File,
						Subgraph:   fd.Subgraph,
						Coordinate: typeName + "." + fn,
						Severity:   "error",
						Rule:       "FED_INCOMPATIBLE_ARG_TYPE",
						Message:    fmt.Sprintf("Field %q.%q has conflicting argument signatures across subgraphs: %q in %q vs %q in %q.", typeName, fn, baseArgs, fdefs[0].Subgraph, fd.ArgsSig, fd.Subgraph),
						Hint:       "Align field argument names and types identically across subgraphs.",
					})
				}
			}

			// Determine resolvable owners (non-external, respecting @override)
			overrideMap := make(map[string]string) // overriddenSG -> overridingSG
			for _, fd := range fdefs {
				if fd.OverrideFrom != "" {
					overrideMap[fd.OverrideFrom] = fd.Subgraph
				}
			}

			var owners []*sgField
			var externalIn []string
			var tags []string
			tagSet := make(map[string]bool)
			inaccessible := false
			for _, fd := range fdefs {
				if fd.Inaccessible {
					inaccessible = true
				}
				for _, t := range fd.Tags {
					if !tagSet[t] {
						tagSet[t] = true
						tags = append(tags, t)
					}
				}
				if fd.External {
					externalIn = append(externalIn, fd.Subgraph)
					continue
				}
				if _, overridden := overrideMap[fd.Subgraph]; overridden {
					continue
				}
				owners = append(owners, fd)
			}

			// Check non-external owners exist (catches --delete removing sole owner of an @external field!)
			if len(owners) == 0 && len(externalIn) > 0 {
				res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
					Subgraph:   externalIn[0],
					Coordinate: typeName + "." + fn,
					Severity:   "error",
					Rule:       "FED_EXTERNAL_WITHOUT_OWNER",
					Message:    fmt.Sprintf("Field %q.%q is marked @external in %v but has no resolvable owning subgraph.", typeName, fn, externalIn),
					Hint:       "Ensure a subgraph defines this field without @external (or avoid deleting its owning subgraph).",
				})
			}

			// Check key fields vs non-shareable collisions in Federation v2
			isKeyField := isFieldPartOfAnyKey(entityKeys[typeName], fn)
			if len(owners) > 1 && !isKeyField {
				anyFed2 := false
				allShareable := true
				for _, o := range owners {
					if res.FederationVersion[o.Subgraph] == "v2" {
						anyFed2 = true
					}
					if !o.Shareable {
						allShareable = false
					}
				}
				if anyFed2 && !allShareable {
					var sgNames []string
					for _, o := range owners {
						sgNames = append(sgNames, o.Subgraph)
					}
					res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
						File:       owners[0].File,
						Subgraph:   strings.Join(sgNames, ","),
						Coordinate: typeName + "." + fn,
						Severity:   "error",
						Rule:       "FED_NON_SHAREABLE_COLLISION",
						Message:    fmt.Sprintf("Field %q.%q is defined as resolvable in multiple subgraphs (%s) without @shareable in Federation v2.", typeName, fn, strings.Join(sgNames, ", ")),
						Hint:       "Add @shareable to all owning subgraphs, use @override(from: ...) to migrate ownership, or remove any stray unused @shareable directive that triggered Federation v2 mode.",
					})
				}
			}

			// Apply tag contract filters
			excludedByContract := isExcludedByContract(tags, opts.IncludeTags, opts.ExcludeTags)
			if excludedByContract {
				res.ExcludedFields = append(res.ExcludedFields, typeName+"."+fn)
			}

			var ownerNames []string
			for _, o := range owners {
				ownerNames = append(ownerNames, o.Subgraph)
			}
			sort.Strings(ownerNames)
			sort.Strings(externalIn)
			sort.Strings(tags)

			ovFrom := ""
			req := ""
			prov := ""
			shareable := false
			for _, o := range owners {
				if o.OverrideFrom != "" {
					ovFrom = o.OverrideFrom
				}
				if o.Requires != "" {
					req = o.Requires
				}
				if o.Provides != "" {
					prov = o.Provides
				}
				if o.Shareable {
					shareable = true
				}
			}

			res.Ownership = append(res.Ownership, FieldOwnership{
				TypeName:     typeName,
				FieldName:    fn,
				FieldType:    baseType,
				Subgraphs:    ownerNames,
				Shareable:    shareable,
				Override:     ovFrom,
				Requires:     req,
				Provides:     prov,
				ExternalIn:   externalIn,
				Tags:         tags,
				Inaccessible: inaccessible,
			})

			line := fmt.Sprintf("  %s%s: %s", fn, fdefs[0].ArgsSig, baseType)
			superFields = append(superFields, line)
			if !inaccessible && !excludedByContract {
				clientFields = append(clientFields, line)
			}
		}

		implSet := make(map[string]bool)
		typeInaccessible := false
		var typeTags []string
		for _, obj := range defs {
			if obj.Inaccessible {
				typeInaccessible = true
			}
			typeTags = append(typeTags, obj.Tags...)
			for _, im := range obj.Implements {
				implSet[im] = true
			}
		}
		typeExcluded := isExcludedByContract(typeTags, opts.IncludeTags, opts.ExcludeTags)
		if typeExcluded {
			res.ExcludedFields = append(res.ExcludedFields, typeName)
		}
		implSuffix := ""
		if len(implSet) > 0 {
			implSuffix = " implements " + strings.Join(sortedMapKeys(implSet), " & ")
		}
		if len(superFields) > 0 {
			composedObjects = append(composedObjects, fmt.Sprintf("type %s%s {\n%s\n}", typeName, implSuffix, strings.Join(superFields, "\n")))
		}
		if !typeInaccessible && !typeExcluded && (len(clientFields) > 0 || isRoot && len(clientFields) > 0) {
			clientObjects = append(clientObjects, fmt.Sprintf("type %s%s {\n%s\n}", typeName, implSuffix, strings.Join(clientFields, "\n")))
		}
	}

	// Ensure a Query root type exists in both supergraph and filtered client contract
	hasSuperQuery := false
	for _, o := range composedObjects {
		if strings.HasPrefix(o, "type Query ") || strings.HasPrefix(o, "type Query{") {
			hasSuperQuery = true
			break
		}
	}
	if !hasSuperQuery {
		res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
			Severity: "error",
			Rule:     "FED_MISSING_QUERY_ROOT",
			Message:  "Composed schema has no Query root type.",
			Hint:     "Define at least one field on `type Query` in one of the subgraphs.",
		})
	} else if len(opts.IncludeTags) > 0 || len(opts.ExcludeTags) > 0 {
		hasClientQuery := false
		for _, o := range clientObjects {
			if strings.HasPrefix(o, "type Query ") || strings.HasPrefix(o, "type Query{") {
				hasClientQuery = true
				break
			}
		}
		if !hasClientQuery {
			res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
				Severity: "error",
				Rule:     "FED_CONTRACT_EMPTY_QUERY_ROOT",
				Message:  "Tag contract filtering removed all fields from the Query root type.",
				Hint:     "Ensure at least one Query root field matches your --tag-include / --tag-exclude contract filters.",
			})
		}
	}

	// Validate shared Input types (detect silent optional-field drops!)
	var composedInputs []string
	for _, inName := range sortedMapKeys(allInputs) {
		defs := allInputs[inName]
		allFieldNames := make(map[string]int)
		fieldTypes := make(map[string]string)
		fieldMandatory := make(map[string]bool)
		for _, d := range defs {
			for fn, f := range d.Fields {
				allFieldNames[fn]++
				if prev, ok := fieldTypes[fn]; ok && prev != f.TypeStr {
					res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
						File:       d.File,
						Subgraph:   d.Subgraph,
						Coordinate: inName + "." + fn,
						Severity:   "error",
						Rule:       "FED_INCOMPATIBLE_INPUT_FIELD",
						Message:    fmt.Sprintf("Input field %q.%q has conflicting types: %q vs %q.", inName, fn, prev, f.TypeStr),
						Hint:       "Align input field types across all subgraphs defining " + inName + ".",
					})
				}
				fieldTypes[fn] = f.TypeStr
				if f.Mandatory {
					fieldMandatory[fn] = true
				}
			}
		}
		var kept []string
		for _, fn := range sortedMapKeys(allFieldNames) {
			cnt := allFieldNames[fn]
			if cnt < len(defs) {
				if fieldMandatory[fn] {
					res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
						Coordinate: inName + "." + fn,
						Severity:   "error",
						Rule:       "FED_MISSING_MANDATORY_INPUT_FIELD",
						Message:    fmt.Sprintf("Required input field %q.%q is present in only %d of %d subgraphs.", inName, fn, cnt, len(defs)),
						Hint:       "Define required input fields in every subgraph that shares input type " + inName + ".",
					})
				} else {
					res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
						Coordinate: inName + "." + fn,
						Severity:   "error",
						Rule:       "FED_INPUT_OPTIONAL_FIELD_DROP",
						Message:    fmt.Sprintf("Optional input field %q.%q is defined in only %d of %d subgraphs and will be silently dropped by Federation input-intersection.", inName, fn, cnt, len(defs)),
						Hint:       fmt.Sprintf("Add optional field `%s: %s` to all subgraphs sharing input %q, or use distinct subgraph-scoped input names.", fn, fieldTypes[fn], inName),
					})
				}
				continue
			}
			kept = append(kept, fmt.Sprintf("  %s: %s", fn, fieldTypes[fn]))
		}
		if len(kept) > 0 {
			composedInputs = append(composedInputs, fmt.Sprintf("input %s {\n%s\n}", inName, strings.Join(kept, "\n")))
		}
	}

	// Compose enums, scalars, interfaces, unions
	var parts []string
	var clientParts []string
	for _, sc := range sortedMapKeys(allScalars) {
		parts = append(parts, "scalar "+sc)
		clientParts = append(clientParts, "scalar "+sc)
	}
	for _, en := range sortedMapKeys(allEnums) {
		vals := make(map[string]bool)
		for _, d := range allEnums[en] {
			for _, v := range d.Values {
				vals[v] = true
			}
		}
		vlist := sortedMapKeys(vals)
		blk := fmt.Sprintf("enum %s {\n  %s\n}", en, strings.Join(vlist, "\n  "))
		parts = append(parts, blk)
		clientParts = append(clientParts, blk)
	}
	for _, un := range sortedMapKeys(allUnions) {
		members := sortedMapKeys(allUnions[un])
		blk := fmt.Sprintf("union %s = %s", un, strings.Join(members, " | "))
		parts = append(parts, blk)
		clientParts = append(clientParts, blk)
	}
	for _, inf := range sortedMapKeys(allInterfaces) {
		var fs []string
		for _, fn := range sortedMapKeys(allInterfaces[inf]) {
			fs = append(fs, fmt.Sprintf("  %s: %s", fn, allInterfaces[inf][fn]))
		}
		blk := fmt.Sprintf("interface %s {\n%s\n}", inf, strings.Join(fs, "\n"))
		parts = append(parts, blk)
		clientParts = append(clientParts, blk)
	}
	parts = append(parts, composedInputs...)
	parts = append(parts, composedObjects...)

	if len(res.Diagnostics) == 0 {
		superSDL := strings.Join(parts, "\n\n") + "\n"
		filteredClientSDL, excludedItems, contractDiags := buildFilteredClientSDL(superSDL, active, opts)
		if len(contractDiags) > 0 {
			res.Diagnostics = append(res.Diagnostics, contractDiags...)
		} else {
			res.SupergraphSDL = superSDL
			res.ClientSDL = filteredClientSDL
			if len(excludedItems) > 0 {
				res.ExcludedFields = excludedItems
			}
		}
	}
	res.Composed = len(res.Diagnostics) == 0
	return res
}

func detectFedVersion(doc *ast.Document, sg SubgraphInput) (string, []output.Diagnostic) {
	var diags []output.Diagnostic
	hasLinkV2 := false
	hasShareableDef := false
	hasShareableUse := false
	hasComposeDir := false

	// Check schema @link directives
	for i := range doc.SchemaDefinitions {
		for _, lv := range DirectiveValues(doc, doc.SchemaDefinitions[i].Directives.Refs, "link") {
			if strings.Contains(lv["url"], "federation/v2") {
				hasLinkV2 = true
			}
		}
	}
	for i := range doc.SchemaExtensions {
		for _, lv := range DirectiveValues(doc, doc.SchemaExtensions[i].Directives.Refs, "link") {
			if strings.Contains(lv["url"], "federation/v2") {
				hasLinkV2 = true
			}
		}
	}
	for i := range doc.Directives {
		dn := doc.DirectiveNameString(i)
		if dn == "shareable" {
			hasShareableUse = true
		}
		if dn == "composeDirective" {
			hasComposeDir = true
		}
	}
	for i := range doc.DirectiveDefinitions {
		dn := doc.DirectiveDefinitionNameString(i)
		if dn == "shareable" {
			hasShareableDef = true
		}
		if dn == "composeDirective" {
			hasComposeDir = true
		}
	}

	if hasComposeDir {
		diags = append(diags, output.Diagnostic{
			File:     sg.Path,
			Subgraph: sg.Name,
			Severity: "warning",
			Rule:     "FED_UNSUPPORTED_COMPOSE_DIRECTIVE",
			Message:  fmt.Sprintf("Subgraph %q uses @composeDirective, which may require custom directive propagation compatibility verification.", sg.Name),
			Hint:     "Audit custom directive propagation before cutover; escalate via `wg-skills bundle create --redact` if runtime directive retention is required.",
		})
	}

	if hasShareableDef && !hasShareableUse && !hasLinkV2 {
		diags = append(diags, output.Diagnostic{
			File:     sg.Path,
			Subgraph: sg.Name,
			Severity: "warning",
			Rule:     "FED_UNUSED_SHAREABLE_VERSION_FLIP",
			Message:  fmt.Sprintf("Subgraph %q declares `directive @shareable` without using it or importing Federation v2 via @link; this implicitly promotes the subgraph to Federation v2 and enforces strict @shareable checks on all shared fields.", sg.Name),
			Hint:     "Remove the unused `directive @shareable` definition to stay on Federation v1 semantics, or explicitly adopt Federation v2 with `extend schema @link(...)` and annotate shared fields.",
		})
		return "v2", diags
	}
	if hasLinkV2 || hasShareableUse {
		return "v2", diags
	}
	return "v1", diags
}

func parseFieldSetTopLevel(fs string) []string {
	// Parse top-level tokens ignoring nested `{ ... }` selection blocks.
	var out []string
	depth := 0
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tok := cur.String()
			if tok != "__typename" {
				out = append(out, tok)
			}
			cur.Reset()
		}
	}
	for i := 0; i < len(fs); i++ {
		c := fs[i]
		switch c {
		case '{':
			flush()
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
		case ' ', '\t', '\n', '\r', ',':
			if depth == 0 {
				flush()
			}
		default:
			if depth == 0 {
				cur.WriteByte(c)
			}
		}
	}
	flush()
	return out
}

// parseFieldSetNested extracts direct nested field names under a top-level field
// in a Federation fieldset such as `weightGrams dimensions { widthCm heightCm }`.
func parseFieldSetNested(fs string) map[string][]string {
	out := make(map[string][]string)
	tokens := strings.Fields(strings.NewReplacer("{", " { ", "}", " } ", ",", " ").Replace(fs))
	var stack []string
	var lastTok string
	for _, tok := range tokens {
		switch tok {
		case "{":
			if lastTok != "" {
				stack = append(stack, lastTok)
			}
		case "}":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		default:
			if len(stack) == 1 && tok != "__typename" {
				out[stack[0]] = append(out[stack[0]], tok)
			}
			lastTok = tok
		}
	}
	return out
}

func isFieldPartOfAnyKey(bySG map[string][]string, field string) bool {
	for _, keys := range bySG {
		for _, k := range keys {
			for _, kf := range parseFieldSetTopLevel(k) {
				if kf == field {
					return true
				}
			}
		}
	}
	return false
}

func isExcludedByContract(tags, includeTags, excludeTags []string) bool {
	tagSet := make(map[string]bool, len(tags))
	for _, t := range tags {
		tagSet[t] = true
	}
	for _, ex := range excludeTags {
		if tagSet[ex] {
			return true
		}
	}
	if len(includeTags) > 0 {
		matched := false
		for _, inc := range includeTags {
			if tagSet[inc] {
				matched = true
				break
			}
		}
		if !matched {
			return true
		}
	}
	return false
}

func formatFieldArgs(doc *ast.Document, f ast.FieldDefinition) string {
	if !f.HasArgumentsDefinitions || len(f.ArgumentsDefinition.Refs) == 0 {
		return ""
	}
	var parts []string
	for _, r := range f.ArgumentsDefinition.Refs {
		iv := doc.InputValueDefinitions[r]
		an := doc.InputValueDefinitionNameString(r)
		at := TypeString(doc, iv.Type)
		sig := an + ": " + at
		if iv.DefaultValue.IsDefined {
			if dv := valueToString(doc, iv.DefaultValue.Value); dv != "" {
				if iv.DefaultValue.Value.Kind == ast.ValueKindString {
					sig += fmt.Sprintf(" = %q", dv)
				} else {
					sig += " = " + dv
				}
			}
		}
		parts = append(parts, sig)
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
