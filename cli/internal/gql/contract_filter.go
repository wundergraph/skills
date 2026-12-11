package gql

import (
	"fmt"
	"strings"

	"github.com/wundergraph/graphql-go-tools/v2/pkg/ast"

	"github.com/wundergraph/skills/cli/internal/output"
)

type contractMeta struct {
	inaccessible bool
	tags         []string
}

func (m *contractMeta) merge(doc *ast.Document, dirRefs []int) {
	if HasDirective(doc, dirRefs, "inaccessible") {
		m.inaccessible = true
	}
	for _, tv := range DirectiveValues(doc, dirRefs, "tag") {
		if t := strings.TrimSpace(tv["name"]); t != "" {
			m.tags = append(m.tags, t)
		}
	}
}

func (m *contractMeta) isHidden(includeTags, excludeTags []string) bool {
	if m == nil {
		return false
	}
	return m.inaccessible || isExcludedByContract(m.tags, includeTags, excludeTags)
}

type contractArg struct {
	name       string
	typeStr    string
	namedType  string
	required   bool
	defaultVal string
	meta       contractMeta
}

type contractField struct {
	name      string
	typeStr   string
	namedType string
	args      []contractArg
	meta      contractMeta
}

type contractObject struct {
	name       string
	implements map[string]bool
	fields     map[string]*contractField
	meta       contractMeta
}

type contractInput struct {
	name   string
	fields map[string]*contractArg
	meta   contractMeta
}

type contractEnum struct {
	name   string
	values map[string]*contractMeta
	meta   contractMeta
}

type contractUnion struct {
	name    string
	members map[string]bool
	meta    contractMeta
}

// buildFilteredClientSDL constructs a self-consistent, valid client SDL by
// enforcing @inaccessible and --tag-include/--tag-exclude across every schema
// element (types, fields, arguments, enum values, input fields, interfaces,
// unions, scalars) and pruning dangling type references to a fixed point.
func buildFilteredClientSDL(supergraphSDL string, subgraphs []SubgraphInput, opts ComposeOptions) (string, []string, []output.Diagnostic) {
	var diags []output.Diagnostic
	var excluded []string

	// 1. Collect @inaccessible and @tag metadata across all active subgraphs.
	typeMeta := map[string]*contractMeta{}
	fieldMeta := map[string]*contractMeta{}      // Type.field
	argMeta := map[string]*contractMeta{}        // Type.field(arg)
	enumValMeta := map[string]*contractMeta{}    // Enum.VAL
	inputFieldMeta := map[string]*contractMeta{} // Input.field

	getOrInit := func(m map[string]*contractMeta, key string) *contractMeta {
		if m[key] == nil {
			m[key] = &contractMeta{}
		}
		return m[key]
	}

	for _, sg := range subgraphs {
		doc, pDiags := ParseDocument(sg.SDL, sg.Path)
		if len(pDiags) > 0 {
			continue
		}
		for i := range doc.ScalarTypeDefinitions {
			getOrInit(typeMeta, doc.ScalarTypeDefinitionNameString(i)).merge(doc, doc.ScalarTypeDefinitions[i].Directives.Refs)
		}
		for i := range doc.EnumTypeDefinitions {
			en := doc.EnumTypeDefinitionNameString(i)
			getOrInit(typeMeta, en).merge(doc, doc.EnumTypeDefinitions[i].Directives.Refs)
			for _, vr := range doc.EnumTypeDefinitions[i].EnumValuesDefinition.Refs {
				vn := doc.EnumValueDefinitionNameString(vr)
				getOrInit(enumValMeta, en+"."+vn).merge(doc, doc.EnumValueDefinitions[vr].Directives.Refs)
			}
		}
		for i := range doc.EnumTypeExtensions {
			en := doc.EnumTypeExtensionNameString(i)
			getOrInit(typeMeta, en).merge(doc, doc.EnumTypeExtensions[i].Directives.Refs)
			for _, vr := range doc.EnumTypeExtensions[i].EnumValuesDefinition.Refs {
				vn := doc.EnumValueDefinitionNameString(vr)
				getOrInit(enumValMeta, en+"."+vn).merge(doc, doc.EnumValueDefinitions[vr].Directives.Refs)
			}
		}
		for i := range doc.UnionTypeDefinitions {
			getOrInit(typeMeta, doc.UnionTypeDefinitionNameString(i)).merge(doc, doc.UnionTypeDefinitions[i].Directives.Refs)
		}
		for i := range doc.UnionTypeExtensions {
			getOrInit(typeMeta, doc.UnionTypeExtensionNameString(i)).merge(doc, doc.UnionTypeExtensions[i].Directives.Refs)
		}
		visitFieldsMeta := func(tn string, refs []int) {
			for _, fr := range refs {
				fn := doc.FieldDefinitionNameString(fr)
				f := doc.FieldDefinitions[fr]
				getOrInit(fieldMeta, tn+"."+fn).merge(doc, f.Directives.Refs)
				for _, ar := range f.ArgumentsDefinition.Refs {
					an := doc.InputValueDefinitionNameString(ar)
					getOrInit(argMeta, tn+"."+fn+"("+an+")").merge(doc, doc.InputValueDefinitions[ar].Directives.Refs)
				}
			}
		}
		for i := range doc.InterfaceTypeDefinitions {
			in := doc.InterfaceTypeDefinitionNameString(i)
			getOrInit(typeMeta, in).merge(doc, doc.InterfaceTypeDefinitions[i].Directives.Refs)
			visitFieldsMeta(in, doc.InterfaceTypeDefinitions[i].FieldsDefinition.Refs)
		}
		for i := range doc.InterfaceTypeExtensions {
			in := doc.InterfaceTypeExtensionNameString(i)
			getOrInit(typeMeta, in).merge(doc, doc.InterfaceTypeExtensions[i].Directives.Refs)
			visitFieldsMeta(in, doc.InterfaceTypeExtensions[i].FieldsDefinition.Refs)
		}
		for i := range doc.ObjectTypeDefinitions {
			tn := doc.ObjectTypeDefinitionNameString(i)
			getOrInit(typeMeta, tn).merge(doc, doc.ObjectTypeDefinitions[i].Directives.Refs)
			visitFieldsMeta(tn, doc.ObjectTypeDefinitions[i].FieldsDefinition.Refs)
		}
		for i := range doc.ObjectTypeExtensions {
			tn := doc.ObjectTypeExtensionNameString(i)
			getOrInit(typeMeta, tn).merge(doc, doc.ObjectTypeExtensions[i].Directives.Refs)
			visitFieldsMeta(tn, doc.ObjectTypeExtensions[i].FieldsDefinition.Refs)
		}
		visitInputMeta := func(inName string, refs []int) {
			for _, r := range refs {
				fn := doc.InputValueDefinitionNameString(r)
				getOrInit(inputFieldMeta, inName+"."+fn).merge(doc, doc.InputValueDefinitions[r].Directives.Refs)
			}
		}
		for i := range doc.InputObjectTypeDefinitions {
			inName := doc.InputObjectTypeDefinitionNameString(i)
			getOrInit(typeMeta, inName).merge(doc, doc.InputObjectTypeDefinitions[i].Directives.Refs)
			visitInputMeta(inName, doc.InputObjectTypeDefinitions[i].InputFieldsDefinition.Refs)
		}
		for i := range doc.InputObjectTypeExtensions {
			inName := doc.InputObjectTypeExtensionNameString(i)
			getOrInit(typeMeta, inName).merge(doc, doc.InputObjectTypeExtensions[i].Directives.Refs)
			visitInputMeta(inName, doc.InputObjectTypeExtensions[i].InputFieldsDefinition.Refs)
		}
	}

	// 2. Parse the composed supergraph SDL into mutable structures.
	sdoc, pDiags := ParseDocument(supergraphSDL, "supergraph.graphql")
	if len(pDiags) > 0 {
		return "", nil, pDiags
	}

	scalars := map[string]bool{}
	enums := map[string]*contractEnum{}
	unions := map[string]*contractUnion{}
	ifaces := map[string]*contractObject{}
	inputs := map[string]*contractInput{}
	objects := map[string]*contractObject{}
	excludedTypes := map[string]bool{}

	for i := range sdoc.ScalarTypeDefinitions {
		name := sdoc.ScalarTypeDefinitionNameString(i)
		if typeMeta[name].isHidden(opts.IncludeTags, opts.ExcludeTags) {
			excludedTypes[name] = true
			excluded = append(excluded, name)
			continue
		}
		scalars[name] = true
	}

	for i := range sdoc.EnumTypeDefinitions {
		name := sdoc.EnumTypeDefinitionNameString(i)
		if typeMeta[name].isHidden(opts.IncludeTags, opts.ExcludeTags) {
			excludedTypes[name] = true
			excluded = append(excluded, name)
			continue
		}
		ce := &contractEnum{name: name, values: map[string]*contractMeta{}}
		for _, vr := range sdoc.EnumTypeDefinitions[i].EnumValuesDefinition.Refs {
			vn := sdoc.EnumValueDefinitionNameString(vr)
			if enumValMeta[name+"."+vn].isHidden(opts.IncludeTags, opts.ExcludeTags) {
				excluded = append(excluded, name+"."+vn)
				continue
			}
			ce.values[vn] = enumValMeta[name+"."+vn]
		}
		if len(ce.values) == 0 {
			excludedTypes[name] = true
			excluded = append(excluded, name)
			continue
		}
		enums[name] = ce
	}

	for i := range sdoc.UnionTypeDefinitions {
		name := sdoc.UnionTypeDefinitionNameString(i)
		if typeMeta[name].isHidden(opts.IncludeTags, opts.ExcludeTags) {
			excludedTypes[name] = true
			excluded = append(excluded, name)
			continue
		}
		cu := &contractUnion{name: name, members: map[string]bool{}}
		for _, mr := range sdoc.UnionTypeDefinitions[i].UnionMemberTypes.Refs {
			cu.members[NamedTypeOf(sdoc, mr)] = true
		}
		unions[name] = cu
	}

	extractFields := func(tn string, refs []int) map[string]*contractField {
		out := map[string]*contractField{}
		for _, fr := range refs {
			fn := sdoc.FieldDefinitionNameString(fr)
			if fieldMeta[tn+"."+fn].isHidden(opts.IncludeTags, opts.ExcludeTags) {
				excluded = append(excluded, tn+"."+fn)
				continue
			}
			f := sdoc.FieldDefinitions[fr]
			cf := &contractField{
				name:      fn,
				typeStr:   TypeString(sdoc, f.Type),
				namedType: NamedTypeOf(sdoc, f.Type),
			}
			dropField := false
			for _, ar := range f.ArgumentsDefinition.Refs {
				iv := sdoc.InputValueDefinitions[ar]
				an := sdoc.InputValueDefinitionNameString(ar)
				ts := TypeString(sdoc, iv.Type)
				req := strings.HasSuffix(ts, "!") && !iv.DefaultValue.IsDefined
				am := argMeta[tn+"."+fn+"("+an+")"]
				if am.isHidden(opts.IncludeTags, opts.ExcludeTags) {
					excluded = append(excluded, tn+"."+fn+"("+an+")")
					if req {
						dropField = true
					}
					continue
				}
				dv := ""
				if iv.DefaultValue.IsDefined {
					dv = ValueString(sdoc, iv.DefaultValue.Value)
				}
				cf.args = append(cf.args, contractArg{
					name:       an,
					typeStr:    ts,
					namedType:  NamedTypeOf(sdoc, iv.Type),
					required:   req,
					defaultVal: dv,
				})
			}
			if dropField {
				excluded = append(excluded, tn+"."+fn)
				continue
			}
			out[fn] = cf
		}
		return out
	}

	for i := range sdoc.InterfaceTypeDefinitions {
		name := sdoc.InterfaceTypeDefinitionNameString(i)
		if typeMeta[name].isHidden(opts.IncludeTags, opts.ExcludeTags) {
			excludedTypes[name] = true
			excluded = append(excluded, name)
			continue
		}
		fs := extractFields(name, sdoc.InterfaceTypeDefinitions[i].FieldsDefinition.Refs)
		if len(fs) == 0 {
			excludedTypes[name] = true
			excluded = append(excluded, name)
			continue
		}
		ifaces[name] = &contractObject{name: name, fields: fs}
	}

	for i := range sdoc.InputObjectTypeDefinitions {
		name := sdoc.InputObjectTypeDefinitionNameString(i)
		if typeMeta[name].isHidden(opts.IncludeTags, opts.ExcludeTags) {
			excludedTypes[name] = true
			excluded = append(excluded, name)
			continue
		}
		ci := &contractInput{name: name, fields: map[string]*contractArg{}}
		dropInput := false
		for _, r := range sdoc.InputObjectTypeDefinitions[i].InputFieldsDefinition.Refs {
			iv := sdoc.InputValueDefinitions[r]
			fn := sdoc.InputValueDefinitionNameString(r)
			ts := TypeString(sdoc, iv.Type)
			req := strings.HasSuffix(ts, "!") && !iv.DefaultValue.IsDefined
			if inputFieldMeta[name+"."+fn].isHidden(opts.IncludeTags, opts.ExcludeTags) {
				excluded = append(excluded, name+"."+fn)
				if req {
					dropInput = true
				}
				continue
			}
			dv := ""
			if iv.DefaultValue.IsDefined {
				dv = ValueString(sdoc, iv.DefaultValue.Value)
			}
			ci.fields[fn] = &contractArg{
				name:       fn,
				typeStr:    ts,
				namedType:  NamedTypeOf(sdoc, iv.Type),
				required:   req,
				defaultVal: dv,
			}
		}
		if dropInput || len(ci.fields) == 0 {
			excludedTypes[name] = true
			excluded = append(excluded, name)
			continue
		}
		inputs[name] = ci
	}

	for i := range sdoc.ObjectTypeDefinitions {
		name := sdoc.ObjectTypeDefinitionNameString(i)
		if typeMeta[name].isHidden(opts.IncludeTags, opts.ExcludeTags) {
			excludedTypes[name] = true
			excluded = append(excluded, name)
			continue
		}
		impls := map[string]bool{}
		for _, ir := range sdoc.ObjectTypeDefinitions[i].ImplementsInterfaces.Refs {
			impls[NamedTypeOf(sdoc, ir)] = true
		}
		fs := extractFields(name, sdoc.ObjectTypeDefinitions[i].FieldsDefinition.Refs)
		if len(fs) == 0 {
			excludedTypes[name] = true
			excluded = append(excluded, name)
			continue
		}
		objects[name] = &contractObject{name: name, implements: impls, fields: fs}
	}

	// 3. Fixed-point transitive pruning of dangling references to excludedTypes.
	changed := true
	for changed {
		changed = false

		// Unions: drop excluded members
		for name, cu := range unions {
			for m := range cu.members {
				if excludedTypes[m] {
					delete(cu.members, m)
					changed = true
				}
			}
			if len(cu.members) == 0 {
				delete(unions, name)
				excludedTypes[name] = true
				excluded = append(excluded, name)
				changed = true
			}
		}

		// Inputs: drop fields referencing excluded types
		for name, ci := range inputs {
			dropInput := false
			for fn, f := range ci.fields {
				if excludedTypes[f.namedType] {
					delete(ci.fields, fn)
					excluded = append(excluded, name+"."+fn)
					if f.required {
						dropInput = true
					}
					changed = true
				}
			}
			if dropInput || len(ci.fields) == 0 {
				delete(inputs, name)
				excludedTypes[name] = true
				excluded = append(excluded, name)
				changed = true
			}
		}

		pruneFields := func(co *contractObject) bool {
			did := false
			for fn, f := range co.fields {
				if excludedTypes[f.namedType] {
					delete(co.fields, fn)
					excluded = append(excluded, co.name+"."+fn)
					did = true
					continue
				}
				var keptArgs []contractArg
				dropField := false
				for _, a := range f.args {
					if excludedTypes[a.namedType] {
						if a.required {
							dropField = true
						}
						did = true
						continue
					}
					keptArgs = append(keptArgs, a)
				}
				if dropField {
					delete(co.fields, fn)
					excluded = append(excluded, co.name+"."+fn)
					did = true
					continue
				}
				f.args = keptArgs
			}
			return did
		}

		// Interfaces
		for name, ci := range ifaces {
			if pruneFields(ci) {
				changed = true
			}
			if len(ci.fields) == 0 {
				delete(ifaces, name)
				excludedTypes[name] = true
				excluded = append(excluded, name)
				changed = true
			}
		}

		// Objects
		for name, co := range objects {
			for im := range co.implements {
				if excludedTypes[im] {
					delete(co.implements, im)
					changed = true
				}
			}
			if pruneFields(co) {
				changed = true
			}
			if len(co.fields) == 0 {
				delete(objects, name)
				excludedTypes[name] = true
				excluded = append(excluded, name)
				changed = true
			}
		}
	}

	if _, hasQuery := objects["Query"]; !hasQuery {
		diags = append(diags, output.Diagnostic{
			Severity: "error",
			Rule:     "FED_CONTRACT_EMPTY_QUERY_ROOT",
			Message:  "Contract filtering (@inaccessible / --tag-include / --tag-exclude) removed all reachable fields from the Query root type.",
			Hint:     "Ensure at least one Query root field and its return type remain visible under your contract filter.",
		})
		return "", excluded, diags
	}

	// 4. Emit deterministic client SDL.
	var parts []string
	for _, sc := range sortedMapKeys(scalars) {
		parts = append(parts, "scalar "+sc)
	}
	for _, en := range sortedMapKeys(enums) {
		vlist := sortedMapKeys(enums[en].values)
		parts = append(parts, fmt.Sprintf("enum %s {\n  %s\n}", en, strings.Join(vlist, "\n  ")))
	}
	for _, un := range sortedMapKeys(unions) {
		members := sortedMapKeys(unions[un].members)
		parts = append(parts, fmt.Sprintf("union %s = %s", un, strings.Join(members, " | ")))
	}
	formatArgs := func(args []contractArg) string {
		if len(args) == 0 {
			return ""
		}
		var out []string
		for _, a := range args {
			s := fmt.Sprintf("%s: %s", a.name, a.typeStr)
			if a.defaultVal != "" {
				s += " = " + a.defaultVal
			}
			out = append(out, s)
		}
		return "(" + strings.Join(out, ", ") + ")"
	}
	for _, inf := range sortedMapKeys(ifaces) {
		ci := ifaces[inf]
		var flines []string
		for _, fn := range sortedMapKeys(ci.fields) {
			f := ci.fields[fn]
			flines = append(flines, fmt.Sprintf("  %s%s: %s", fn, formatArgs(f.args), f.typeStr))
		}
		parts = append(parts, fmt.Sprintf("interface %s {\n%s\n}", inf, strings.Join(flines, "\n")))
	}
	for _, inName := range sortedMapKeys(inputs) {
		ci := inputs[inName]
		var flines []string
		for _, fn := range sortedMapKeys(ci.fields) {
			f := ci.fields[fn]
			s := fmt.Sprintf("  %s: %s", fn, f.typeStr)
			if f.defaultVal != "" {
				s += " = " + f.defaultVal
			}
			flines = append(flines, s)
		}
		parts = append(parts, fmt.Sprintf("input %s {\n%s\n}", inName, strings.Join(flines, "\n")))
	}
	for _, tn := range sortedMapKeys(objects) {
		co := objects[tn]
		implSuffix := ""
		if len(co.implements) > 0 {
			implSuffix = " implements " + strings.Join(sortedMapKeys(co.implements), " & ")
		}
		var flines []string
		for _, fn := range sortedMapKeys(co.fields) {
			f := co.fields[fn]
			flines = append(flines, fmt.Sprintf("  %s%s: %s", fn, formatArgs(f.args), f.typeStr))
		}
		parts = append(parts, fmt.Sprintf("type %s%s {\n%s\n}", tn, implSuffix, strings.Join(flines, "\n")))
	}

	clientSDL := strings.Join(parts, "\n\n") + "\n"

	// 5. Self-check: parse emitted clientSDL and verify zero dangling type references.
	cdoc, cDiags := ParseDocument(clientSDL, "client-contract.graphql")
	if len(cDiags) > 0 {
		return "", excluded, cDiags
	}
	defined := map[string]bool{}
	for i := range cdoc.ScalarTypeDefinitions {
		defined[cdoc.ScalarTypeDefinitionNameString(i)] = true
	}
	for i := range cdoc.EnumTypeDefinitions {
		defined[cdoc.EnumTypeDefinitionNameString(i)] = true
	}
	for i := range cdoc.UnionTypeDefinitions {
		defined[cdoc.UnionTypeDefinitionNameString(i)] = true
	}
	for i := range cdoc.InterfaceTypeDefinitions {
		defined[cdoc.InterfaceTypeDefinitionNameString(i)] = true
	}
	for i := range cdoc.InputObjectTypeDefinitions {
		defined[cdoc.InputObjectTypeDefinitionNameString(i)] = true
	}
	for i := range cdoc.ObjectTypeDefinitions {
		defined[cdoc.ObjectTypeDefinitionNameString(i)] = true
	}
	checkRef := func(coord, ref string) {
		if ref == "" || IsBuiltinScalar(ref) || defined[ref] {
			return
		}
		diags = append(diags, output.Diagnostic{
			Coordinate: coord,
			Severity:   "error",
			Rule:       "FED_CONTRACT_DANGLING_TYPE",
			Message:    fmt.Sprintf("Filtered client contract at %s references undefined type %q.", coord, ref),
			Hint:       "Ensure all types referenced by exposed fields, arguments, inputs, and unions are included in the contract.",
		})
	}
	for i := range cdoc.ObjectTypeDefinitions {
		tn := cdoc.ObjectTypeDefinitionNameString(i)
		for _, ir := range cdoc.ObjectTypeDefinitions[i].ImplementsInterfaces.Refs {
			checkRef(tn, NamedTypeOf(cdoc, ir))
		}
		for _, fr := range cdoc.ObjectTypeDefinitions[i].FieldsDefinition.Refs {
			fn := cdoc.FieldDefinitionNameString(fr)
			f := cdoc.FieldDefinitions[fr]
			checkRef(tn+"."+fn, NamedTypeOf(cdoc, f.Type))
			for _, ar := range f.ArgumentsDefinition.Refs {
				checkRef(tn+"."+fn+"("+cdoc.InputValueDefinitionNameString(ar)+")", NamedTypeOf(cdoc, cdoc.InputValueDefinitions[ar].Type))
			}
		}
	}
	for i := range cdoc.InterfaceTypeDefinitions {
		tn := cdoc.InterfaceTypeDefinitionNameString(i)
		for _, fr := range cdoc.InterfaceTypeDefinitions[i].FieldsDefinition.Refs {
			fn := cdoc.FieldDefinitionNameString(fr)
			f := cdoc.FieldDefinitions[fr]
			checkRef(tn+"."+fn, NamedTypeOf(cdoc, f.Type))
			for _, ar := range f.ArgumentsDefinition.Refs {
				checkRef(tn+"."+fn+"("+cdoc.InputValueDefinitionNameString(ar)+")", NamedTypeOf(cdoc, cdoc.InputValueDefinitions[ar].Type))
			}
		}
	}
	for i := range cdoc.InputObjectTypeDefinitions {
		inName := cdoc.InputObjectTypeDefinitionNameString(i)
		for _, r := range cdoc.InputObjectTypeDefinitions[i].InputFieldsDefinition.Refs {
			checkRef(inName+"."+cdoc.InputValueDefinitionNameString(r), NamedTypeOf(cdoc, cdoc.InputValueDefinitions[r].Type))
		}
	}
	for i := range cdoc.UnionTypeDefinitions {
		un := cdoc.UnionTypeDefinitionNameString(i)
		for _, mr := range cdoc.UnionTypeDefinitions[i].UnionMemberTypes.Refs {
			checkRef(un, NamedTypeOf(cdoc, mr))
		}
	}

	return clientSDL, excluded, diags
}
