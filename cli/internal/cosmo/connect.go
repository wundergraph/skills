package cosmo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/wundergraph/skills/cli/internal/gql"
	"github.com/wundergraph/skills/cli/internal/output"
)

type ConnectCheckResult struct {
	Valid       bool                `json:"valid"`
	Mode        string              `json:"mode"` // "sidecar-plugin" | "standalone-grpc"
	RoutingURL  string              `json:"routingUrl"`
	Diagnostics []output.Diagnostic `json:"diagnostics"`
	Warnings    []output.Diagnostic `json:"warnings"`
}

// CheckConnectSubgraph validates a Cosmo Connect gRPC subgraph SDL and routing URL.
func CheckConnectSubgraph(sdl, file, routingURL, mode string) ConnectCheckResult {
	if mode == "" {
		mode = "standalone-grpc"
	}
	res := ConnectCheckResult{
		Mode:        mode,
		RoutingURL:  routingURL,
		Diagnostics: []output.Diagnostic{},
		Warnings:    []output.Diagnostic{},
	}

	doc, parseDiags := gql.ParseDocument(sdl, file)
	if len(parseDiags) > 0 {
		res.Diagnostics = append(res.Diagnostics, parseDiags...)
		return res
	}

	// 1. Routing URL validation: standalone gRPC subgraphs require dns:/// or static:/// (not http://)
	if routingURL != "" && mode == "standalone-grpc" {
		if strings.HasPrefix(routingURL, "http://") || strings.HasPrefix(routingURL, "https://") {
			res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
				File:     file,
				Severity: "error",
				Rule:     "CONNECT_GRPC_ROUTING_URL_SCHEME",
				Message:  fmt.Sprintf("gRPC Connect subgraph routing URL %q uses HTTP(S) scheme instead of gRPC resolver syntax.", routingURL),
				Hint:     "Use `dns:///host:port` (or `static:///host:port`) for Cosmo Connect gRPC subgraphs.",
			})
		}
	}

	// 2. Subscriptions over gRPC check
	for i := range doc.ObjectTypeDefinitions {
		if doc.ObjectTypeDefinitionNameString(i) == "Subscription" && len(doc.ObjectTypeDefinitions[i].FieldsDefinition.Refs) > 0 {
			res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
				File:       file,
				Coordinate: "Subscription",
				Severity:   "error",
				Rule:       "CONNECT_GRPC_SUBSCRIPTION_UNSUPPORTED",
				Message:    "GraphQL Subscription root fields are not supported directly over standard Cosmo Connect gRPC subgraphs.",
				Hint:       "Use Cosmo Streams (EDFS) with an event broker (Kafka/NATS/Redis) or a GraphQL WebSocket/SSE subgraph for subscriptions.",
			})
		}
	}

	res.Valid = len(res.Diagnostics) == 0
	return res
}

type ProtoGenResult struct {
	ServiceName string `json:"serviceName"`
	Proto       string `json:"proto"`
	ProtoLock   string `json:"protoLock"`
}

// GenerateProtoFromSDL compiles a GraphQL SDL (parsed via graphql-go-tools/v2) into
// a deterministic Protobuf v3 service definition plus a stable proto.lock JSON file.
func GenerateProtoFromSDL(sdl, serviceName, goPkg string) (*ProtoGenResult, []output.Diagnostic) {
	return GenerateProtoFromSDLWithLock(sdl, serviceName, goPkg, nil)
}

// GenerateProtoFromSDLWithLock compiles a GraphQL SDL into Protobuf v3 + proto.lock,
// preserving existing field numbers from priorLock so additions stay wire-compatible
// and emitting Lookup<Entity>By<Key> RPCs for Federation @key entities.
func GenerateProtoFromSDLWithLock(sdl, serviceName, goPkg string, priorLock []byte) (*ProtoGenResult, []output.Diagnostic) {
	doc, diags := gql.ParseDocument(sdl, "<sdl>")
	if len(diags) > 0 {
		return nil, diags
	}
	if serviceName == "" {
		serviceName = "SubgraphService"
	}
	if goPkg == "" {
		goPkg = "service/v1"
	}

	prevFields := make(map[string]map[string]int)
	prevReserved := make(map[string]map[int]bool)
	if len(priorLock) > 0 {
		var parsed struct {
			Fields          map[string]map[string]int `json:"fields"`
			ReservedNumbers map[string][]int          `json:"reservedNumbers"`
		}
		if json.Unmarshal(priorLock, &parsed) == nil {
			if parsed.Fields != nil {
				prevFields = parsed.Fields
			}
			for mName, nums := range parsed.ReservedNumbers {
				prevReserved[mName] = make(map[int]bool, len(nums))
				for _, n := range nums {
					prevReserved[mName][n] = true
				}
			}
		}
	}

	assignNum := func(msgName, fieldName string, cur map[string]int) int {
		if prevMsg, ok := prevFields[msgName]; ok {
			if n, exists := prevMsg[fieldName]; exists && n > 0 {
				cur[fieldName] = n
				return n
			}
		}
		maxN := 0
		if prevMsg, ok := prevFields[msgName]; ok {
			for _, v := range prevMsg {
				if v > maxN {
					maxN = v
				}
			}
		}
		for n := range prevReserved[msgName] {
			if n > maxN {
				maxN = n
			}
		}
		for _, v := range cur {
			if v > maxN {
				maxN = v
			}
		}
		cur[fieldName] = maxN + 1
		return maxN + 1
	}

	reservedMap := make(map[string][]int)
	computeReservedLine := func(msgName string, cur map[string]int) string {
		rset := make(map[int]bool)
		for n := range prevReserved[msgName] {
			rset[n] = true
		}
		if prevMsg, ok := prevFields[msgName]; ok {
			for fn, n := range prevMsg {
				if _, stillPresent := cur[fn]; !stillPresent && n > 0 {
					rset[n] = true
				}
			}
		}
		if len(rset) == 0 {
			return ""
		}
		var nums []int
		for n := range rset {
			nums = append(nums, n)
		}
		sort.Ints(nums)
		reservedMap[msgName] = nums
		var parts []string
		for _, n := range nums {
			parts = append(parts, fmt.Sprintf("%d", n))
		}
		return fmt.Sprintf("  reserved %s;", strings.Join(parts, ", "))
	}

	// Track custom scalars so unknown scalar types map cleanly to string
	customScalars := make(map[string]bool)
	for i := range doc.ScalarTypeDefinitions {
		customScalars[doc.ScalarTypeDefinitionNameString(i)] = true
	}

	nestedListWrappers := make(map[string]string) // wrapperName -> innerProtoType
	mapType := func(gqlType string) string {
		t := strings.TrimSpace(strings.TrimSuffix(gqlType, "!"))
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			inner := strings.TrimSpace(strings.TrimSuffix(t[1:len(t)-1], "!"))
			if strings.HasPrefix(inner, "[") && strings.HasSuffix(inner, "]") {
				leaf := strings.TrimSpace(strings.TrimSuffix(inner[1:len(inner)-1], "!"))
				leafProto := gqlScalarToProtoWithScalars(leaf, customScalars)
				wrapper := toPascal(leaf) + "List"
				nestedListWrappers[wrapper] = leafProto
				return "repeated " + wrapper
			}
			return "repeated " + gqlScalarToProtoWithScalars(inner, customScalars)
		}
		return gqlScalarToProtoWithScalars(t, customScalars)
	}

	var b strings.Builder
	b.WriteString("syntax = \"proto3\";\n\n")
	fmt.Fprintf(&b, "package %s;\n\n", strings.ToLower(serviceName)+".v1")
	fmt.Fprintf(&b, "option go_package = %q;\n\n", goPkg)

	lockMap := make(map[string]map[string]int)
	var rpcLines []string
	var enumBlocks []string
	var msgBlocks []string

	// 1. Emit Protobuf enums for GraphQL enums (wire-stable via lockMap + reservedNumbers)
	for i := range doc.EnumTypeDefinitions {
		en := doc.EnumTypeDefinitionNameString(i)
		if strings.HasPrefix(en, "_") {
			continue
		}
		prefix := strings.ToUpper(toSnake(en))
		lockMap[en] = make(map[string]int)
		type enumEntry struct {
			num  int
			line string
		}
		var entries []enumEntry
		for _, vref := range doc.EnumTypeDefinitions[i].EnumValuesDefinition.Refs {
			vn := doc.EnumValueDefinitionNameString(vref)
			num := assignNum(en, vn, lockMap[en])
			entries = append(entries, enumEntry{num: num, line: fmt.Sprintf("  %s_%s = %d;", prefix, strings.ToUpper(vn), num)})
		}
		sort.Slice(entries, func(a, b int) bool { return entries[a].num < entries[b].num })
		lines := []string{fmt.Sprintf("  %s_UNSPECIFIED = 0;", prefix)}
		if resLine := computeReservedLine(en, lockMap[en]); resLine != "" {
			lines = append(lines, resLine)
		}
		for _, e := range entries {
			lines = append(lines, e.line)
		}
		enumBlocks = append(enumBlocks, fmt.Sprintf("enum %s {\n%s\n}", en, strings.Join(lines, "\n")))
	}

	// 2. Emit Protobuf messages for GraphQL input object types
	for i := range doc.InputObjectTypeDefinitions {
		inName := doc.InputObjectTypeDefinitionNameString(i)
		if strings.HasPrefix(inName, "_") {
			continue
		}
		lockMap[inName] = make(map[string]int)
		type fieldEntry struct {
			num  int
			line string
		}
		var entries []fieldEntry
		for _, ivRef := range doc.InputObjectTypeDefinitions[i].InputFieldsDefinition.Refs {
			fn := doc.InputValueDefinitionNameString(ivRef)
			pt := mapType(gql.TypeString(doc, doc.InputValueDefinitions[ivRef].Type))
			sn := toSnake(fn)
			num := assignNum(inName, sn, lockMap[inName])
			entries = append(entries, fieldEntry{num: num, line: fmt.Sprintf("  %s %s = %d;", pt, sn, num)})
		}
		sort.Slice(entries, func(a, b int) bool { return entries[a].num < entries[b].num })
		var fLines []string
		if resLine := computeReservedLine(inName, lockMap[inName]); resLine != "" {
			fLines = append(fLines, resLine)
		}
		for _, e := range entries {
			fLines = append(fLines, e.line)
		}
		msgBlocks = append(msgBlocks, fmt.Sprintf("message %s {\n%s\n}", inName, strings.Join(fLines, "\n")))
	}

	// 3. Emit Protobuf oneof wrapper messages for GraphQL unions (wire-stable + reserved)
	for i := range doc.UnionTypeDefinitions {
		un := doc.UnionTypeDefinitionNameString(i)
		if strings.HasPrefix(un, "_") {
			continue
		}
		lockMap[un] = make(map[string]int)
		type unionEntry struct {
			num  int
			line string
		}
		var entries []unionEntry
		for _, mref := range doc.UnionTypeDefinitions[i].UnionMemberTypes.Refs {
			mn := gql.NamedTypeOf(doc, mref)
			sn := toSnake(mn)
			num := assignNum(un, sn, lockMap[un])
			entries = append(entries, unionEntry{num: num, line: fmt.Sprintf("    %s %s = %d;", mn, sn, num)})
		}
		sort.Slice(entries, func(a, b int) bool { return entries[a].num < entries[b].num })
		var body []string
		if resLine := computeReservedLine(un, lockMap[un]); resLine != "" {
			body = append(body, resLine)
		}
		var oneofLines []string
		for _, e := range entries {
			oneofLines = append(oneofLines, e.line)
		}
		body = append(body, fmt.Sprintf("  oneof value {\n%s\n  }", strings.Join(oneofLines, "\n")))
		msgBlocks = append(msgBlocks, fmt.Sprintf("message %s {\n%s\n}", un, strings.Join(body, "\n")))
	}

	// 4. Emit Protobuf messages for GraphQL interfaces (oneof of concrete implementors, or common fields)
	ifaceImpls := make(map[string][]string)
	for i := range doc.ObjectTypeDefinitions {
		tn := doc.ObjectTypeDefinitionNameString(i)
		for _, ir := range doc.ObjectTypeDefinitions[i].ImplementsInterfaces.Refs {
			inf := gql.NamedTypeOf(doc, ir)
			ifaceImpls[inf] = append(ifaceImpls[inf], tn)
		}
	}
	for i := range doc.InterfaceTypeDefinitions {
		inf := doc.InterfaceTypeDefinitionNameString(i)
		if strings.HasPrefix(inf, "_") {
			continue
		}
		lockMap[inf] = make(map[string]int)
		impls := ifaceImpls[inf]
		sort.Strings(impls)
		if len(impls) > 0 {
			type implEntry struct {
				num  int
				line string
			}
			var entries []implEntry
			for _, mn := range impls {
				sn := toSnake(mn)
				num := assignNum(inf, sn, lockMap[inf])
				entries = append(entries, implEntry{num: num, line: fmt.Sprintf("    %s %s = %d;", mn, sn, num)})
			}
			sort.Slice(entries, func(a, b int) bool { return entries[a].num < entries[b].num })
			var body []string
			if resLine := computeReservedLine(inf, lockMap[inf]); resLine != "" {
				body = append(body, resLine)
			}
			var oneofLines []string
			for _, e := range entries {
				oneofLines = append(oneofLines, e.line)
			}
			body = append(body, fmt.Sprintf("  oneof instance {\n%s\n  }", strings.Join(oneofLines, "\n")))
			msgBlocks = append(msgBlocks, fmt.Sprintf("message %s {\n%s\n}", inf, strings.Join(body, "\n")))
		} else {
			type fieldEntry struct {
				num  int
				line string
			}
			var entries []fieldEntry
			for _, fr := range doc.InterfaceTypeDefinitions[i].FieldsDefinition.Refs {
				fn := doc.FieldDefinitionNameString(fr)
				pt := mapType(gql.TypeString(doc, doc.FieldDefinitions[fr].Type))
				sn := toSnake(fn)
				num := assignNum(inf, sn, lockMap[inf])
				entries = append(entries, fieldEntry{num: num, line: fmt.Sprintf("  %s %s = %d;", pt, sn, num)})
			}
			sort.Slice(entries, func(a, b int) bool { return entries[a].num < entries[b].num })
			var fLines []string
			if resLine := computeReservedLine(inf, lockMap[inf]); resLine != "" {
				fLines = append(fLines, resLine)
			}
			for _, e := range entries {
				fLines = append(fLines, e.line)
			}
			msgBlocks = append(msgBlocks, fmt.Sprintf("message %s {\n%s\n}", inf, strings.Join(fLines, "\n")))
		}
	}

	for i := range doc.ObjectTypeDefinitions {
		tn := doc.ObjectTypeDefinitionNameString(i)
		if strings.HasPrefix(tn, "_") {
			continue
		}
		if tn == "Query" || tn == "Mutation" {
			for _, fr := range doc.ObjectTypeDefinitions[i].FieldsDefinition.Refs {
				fn := doc.FieldDefinitionNameString(fr)
				f := doc.FieldDefinitions[fr]
				rpcName := toPascal(tn) + toPascal(fn)
				reqMsg := rpcName + "Request"
				respMsg := rpcName + "Response"
				rpcLines = append(rpcLines, fmt.Sprintf("  rpc %s(%s) returns (%s) {}", rpcName, reqMsg, respMsg))

				var reqFields []string
				lockMap[reqMsg] = make(map[string]int)
				for _, ar := range f.ArgumentsDefinition.Refs {
					an := doc.InputValueDefinitionNameString(ar)
					pt := mapType(gql.TypeString(doc, doc.InputValueDefinitions[ar].Type))
					sn := toSnake(an)
					num := assignNum(reqMsg, sn, lockMap[reqMsg])
					reqFields = append(reqFields, fmt.Sprintf("  %s %s = %d;", pt, sn, num))
				}
				if resLine := computeReservedLine(reqMsg, lockMap[reqMsg]); resLine != "" {
					reqFields = append([]string{resLine}, reqFields...)
				}
				msgBlocks = append(msgBlocks, fmt.Sprintf("message %s {\n%s\n}", reqMsg, strings.Join(reqFields, "\n")))

				retPt := mapType(gql.TypeString(doc, f.Type))
				fieldKey := toSnake(fn)
				lockMap[respMsg] = make(map[string]int)
				rNum := assignNum(respMsg, fieldKey, lockMap[respMsg])
				msgBlocks = append(msgBlocks, fmt.Sprintf("message %s {\n  %s %s = %d;\n}", respMsg, retPt, fieldKey, rNum))
			}
			continue
		}

		// Domain message
		lockMap[tn] = make(map[string]int)
		type fieldEntry struct {
			num  int
			line string
		}
		var entries []fieldEntry
		for _, fr := range doc.ObjectTypeDefinitions[i].FieldsDefinition.Refs {
			fn := doc.FieldDefinitionNameString(fr)
			pt := mapType(gql.TypeString(doc, doc.FieldDefinitions[fr].Type))
			sn := toSnake(fn)
			num := assignNum(tn, sn, lockMap[tn])
			entries = append(entries, fieldEntry{num: num, line: fmt.Sprintf("  %s %s = %d;", pt, sn, num)})
		}
		sort.Slice(entries, func(a, b int) bool { return entries[a].num < entries[b].num })
		var fLines []string
		if resLine := computeReservedLine(tn, lockMap[tn]); resLine != "" {
			fLines = append(fLines, resLine)
		}
		for _, e := range entries {
			fLines = append(fLines, e.line)
		}
		msgBlocks = append(msgBlocks, fmt.Sprintf("message %s {\n%s\n}", tn, strings.Join(fLines, "\n")))

		// Emit Lookup<Entity>By<Key> RPCs for @key entities
		for _, dref := range doc.ObjectTypeDefinitions[i].Directives.Refs {
			if doc.DirectiveNameString(dref) != "key" {
				continue
			}
			args := gql.DirectiveArgs(doc, dref)
			keyFields := strings.Fields(args["fields"])
			if len(keyFields) == 0 {
				continue
			}
			keyLabel := ""
			for _, kf := range keyFields {
				keyLabel += toPascal(kf)
			}
			rpcName := fmt.Sprintf("Lookup%sBy%s", tn, keyLabel)
			keyMsg := fmt.Sprintf("Lookup%sBy%sRequestKey", tn, keyLabel)
			reqMsg := rpcName + "Request"
			respMsg := rpcName + "Response"
			rpcLines = append(rpcLines, fmt.Sprintf("  rpc %s(%s) returns (%s) {}", rpcName, reqMsg, respMsg))

			lockMap[keyMsg] = make(map[string]int)
			var kLines []string
			for _, kf := range keyFields {
				sn := toSnake(kf)
				num := assignNum(keyMsg, sn, lockMap[keyMsg])
				kLines = append(kLines, fmt.Sprintf("  string %s = %d;", sn, num))
			}
			lockMap[reqMsg] = make(map[string]int)
			kNum := assignNum(reqMsg, "keys", lockMap[reqMsg])
			lockMap[respMsg] = make(map[string]int)
			rNum := assignNum(respMsg, "result", lockMap[respMsg])

			msgBlocks = append(msgBlocks,
				fmt.Sprintf("message %s {\n%s\n}", keyMsg, strings.Join(kLines, "\n")),
				fmt.Sprintf("message %s {\n  repeated %s keys = %d;\n}", reqMsg, keyMsg, kNum),
				fmt.Sprintf("message %s {\n  repeated %s result = %d;\n}", respMsg, tn, rNum),
			)
		}
	}

	// Emit wrapper messages for nested lists (e.g. [[Int!]] -> repeated IntList)
	var wrapperNames []string
	for wn := range nestedListWrappers {
		wrapperNames = append(wrapperNames, wn)
	}
	sort.Strings(wrapperNames)
	for _, wn := range wrapperNames {
		msgBlocks = append(msgBlocks, fmt.Sprintf("message %s {\n  repeated %s items = 1;\n}", wn, nestedListWrappers[wn]))
	}

	fmt.Fprintf(&b, "service %s {\n%s\n}\n\n", serviceName, strings.Join(rpcLines, "\n"))
	if len(enumBlocks) > 0 {
		b.WriteString(strings.Join(enumBlocks, "\n\n"))
		b.WriteString("\n\n")
	}
	b.WriteString(strings.Join(msgBlocks, "\n\n"))
	b.WriteString("\n")

	protoStr := b.String()
	sum := sha256.Sum256([]byte(protoStr))
	lockObj := map[string]any{
		"version":         1,
		"service":         serviceName,
		"sha256":          hex.EncodeToString(sum[:]),
		"fields":          lockMap,
		"reservedNumbers": reservedMap,
	}
	lockRaw, _ := json.MarshalIndent(lockObj, "", "  ")
	return &ProtoGenResult{
		ServiceName: serviceName,
		Proto:       protoStr,
		ProtoLock:   string(lockRaw) + "\n",
	}, nil
}

// OpenAPIToSDL converts an OpenAPI 3.x YAML/JSON spec into a clean consumer-friendly
// Federation v2 GraphQL SDL skeleton.
func OpenAPIToSDL(raw []byte) (string, error) {
	var spec map[string]any
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("extend schema\n  @link(url: \"https://specs.apollo.dev/federation/v2.5\", import: [\"@key\", \"@shareable\"])\n\n")

	// Generate types from components.schemas
	if comp, ok := asMap(spec["components"]); ok {
		if schemas, ok := asMap(comp["schemas"]); ok {
			names := make([]string, 0, len(schemas))
			for k := range schemas {
				names = append(names, k)
			}
			sort.Strings(names)
			for _, name := range names {
				sm, ok := asMap(schemas[name])
				if !ok {
					continue
				}
				props, _ := asMap(sm["properties"])
				reqSet := make(map[string]bool)
				if reqs, ok := sm["required"].([]any); ok {
					for _, r := range reqs {
						reqSet[fmt.Sprint(r)] = true
					}
				}
				pNames := make([]string, 0, len(props))
				for pn := range props {
					pNames = append(pNames, pn)
				}
				sort.Strings(pNames)
				keyDirective := ""
				if _, hasID := props["id"]; hasID {
					keyDirective = " @key(fields: \"id\")"
				}
				fmt.Fprintf(&b, "type %s%s {\n", toPascal(name), keyDirective)
				for _, pn := range pNames {
					pm, _ := asMap(props[pn])
					gt := openAPITypeToGQL(pm, pn == "id")
					if reqSet[pn] || pn == "id" {
						gt += "!"
					}
					fmt.Fprintf(&b, "  %s: %s\n", pn, gt)
				}
				b.WriteString("}\n\n")
			}
		}
	}

	// Generate Query/Mutation fields from paths
	var queryFields []string
	var mutFields []string
	if paths, ok := asMap(spec["paths"]); ok {
		pKeys := make([]string, 0, len(paths))
		for pk := range paths {
			pKeys = append(pKeys, pk)
		}
		sort.Strings(pKeys)
		for _, pk := range pKeys {
			methods, ok := asMap(paths[pk])
			if !ok {
				continue
			}
			for _, mName := range []string{"get", "post", "put", "patch", "delete"} {
				op, ok := asMap(methods[mName])
				if !ok {
					continue
				}
				opID := fmt.Sprint(op["operationId"])
				if opID == "" || opID == "<nil>" {
					opID = mName + toPascal(strings.NewReplacer("/", "_", "{", "", "}", "", "-", "_").Replace(pk))
				}
				fieldName := toCamel(opID)
				retType := resolveOpenAPIResponseType(op)
				argList := resolveOpenAPIArgs(op)
				if mName == "get" {
					if argList != "" {
						queryFields = append(queryFields, fmt.Sprintf("  %s(%s): %s", fieldName, argList, retType))
					} else {
						queryFields = append(queryFields, fmt.Sprintf("  %s: %s", fieldName, retType))
					}
				} else {
					if argList != "" {
						mutFields = append(mutFields, fmt.Sprintf("  %s(%s): %s", fieldName, argList, retType))
					} else {
						mutFields = append(mutFields, fmt.Sprintf("  %s(input: String!): %s", fieldName, retType))
					}
				}
			}
		}
	}
	if len(queryFields) > 0 {
		fmt.Fprintf(&b, "type Query {\n%s\n}\n", strings.Join(queryFields, "\n"))
	}
	if len(mutFields) > 0 {
		fmt.Fprintf(&b, "\ntype Mutation {\n%s\n}\n", strings.Join(mutFields, "\n"))
	}
	return b.String(), nil
}

func resolveOpenAPIResponseType(op map[string]any) string {
	responses, ok := asMap(op["responses"])
	if !ok {
		return "String"
	}
	for _, code := range []string{"200", "201"} {
		resp, ok := asMap(responses[code])
		if !ok {
			continue
		}
		content, ok := asMap(resp["content"])
		if !ok {
			continue
		}
		appJSON, ok := asMap(content["application/json"])
		if !ok {
			continue
		}
		schema, ok := asMap(appJSON["schema"])
		if !ok {
			continue
		}
		return openAPITypeToGQL(schema, false)
	}
	return "Boolean!"
}

func resolveOpenAPIArgs(op map[string]any) string {
	params, ok := op["parameters"].([]any)
	if !ok || len(params) == 0 {
		return ""
	}
	var args []string
	for _, p := range params {
		pm, ok := asMap(p)
		if !ok {
			continue
		}
		name := fmt.Sprint(pm["name"])
		if name == "" || name == "<nil>" {
			continue
		}
		sm, _ := asMap(pm["schema"])
		gt := openAPITypeToGQL(sm, name == "id")
		if req, _ := pm["required"].(bool); req {
			gt += "!"
		}
		args = append(args, fmt.Sprintf("%s: %s", toCamel(name), gt))
	}
	return strings.Join(args, ", ")
}

func openAPITypeToGQL(pm map[string]any, isID bool) string {
	if isID {
		return "ID"
	}
	if ref, ok := pm["$ref"].(string); ok && ref != "" {
		parts := strings.Split(ref, "/")
		return toPascal(parts[len(parts)-1])
	}
	switch fmt.Sprint(pm["type"]) {
	case "integer":
		return "Int"
	case "number":
		return "Float"
	case "boolean":
		return "Boolean"
	case "array":
		if items, ok := asMap(pm["items"]); ok {
			return "[" + openAPITypeToGQL(items, false) + "!]"
		}
		return "[String!]"
	default:
		return "String"
	}
}

func gqlTypeToProto(t string) string {
	t = strings.TrimSpace(t)
	t = strings.TrimSuffix(t, "!")
	if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
		inner := strings.TrimSuffix(t[1:len(t)-1], "!")
		return "repeated " + gqlScalarToProto(inner)
	}
	return gqlScalarToProto(t)
}

func gqlScalarToProtoWithScalars(s string, customScalars map[string]bool) string {
	if customScalars[s] {
		return "string"
	}
	return gqlScalarToProto(s)
}

func gqlScalarToProto(s string) string {
	switch s {
	case "ID", "String", "DateTime", "UUID":
		return "string"
	case "Int":
		return "int32"
	case "Float":
		return "double"
	case "Boolean":
		return "bool"
	default:
		return s
	}
}

func toPascal(s string) string {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == '-' || r == ' ' || r == '.' })
	var b strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		r := []rune(p)
		r[0] = unicode.ToUpper(r[0])
		b.WriteString(string(r))
	}
	return b.String()
}

func toCamel(s string) string {
	p := toPascal(s)
	if p == "" {
		return ""
	}
	r := []rune(p)
	r[0] = unicode.ToLower(r[0])
	return string(r)
}

func toSnake(s string) string {
	var b strings.Builder
	for i, r := range s {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
