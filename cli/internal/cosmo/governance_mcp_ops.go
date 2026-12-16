package cosmo

import (
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/wundergraph/graphql-go-tools/v2/pkg/ast"
	"gopkg.in/yaml.v3"

	"github.com/wundergraph/skills/cli/internal/gql"
	"github.com/wundergraph/skills/cli/internal/output"
	"github.com/wundergraph/skills/cli/internal/security"
)

// ---------------- MCP Gateway Validation ----------------

type MCPToolReport struct {
	Name       string `json:"name"`
	File       string `json:"file"`
	Operation  string `json:"operationType"`
	Valid      bool   `json:"valid"`
	NameLength int    `json:"nameLength"`
}

type MCPValidateResult struct {
	Valid       bool                `json:"valid"`
	ToolCount   int                 `json:"toolCount"`
	Tools       []MCPToolReport     `json:"tools"`
	Diagnostics []output.Diagnostic `json:"diagnostics"`
	Warnings    []output.Diagnostic `json:"warnings"`
}

// ValidateMCPOperations audits a directory of MCP operation .graphql files against
// a schema: validates operations, checks OpenAI's 64-char tool name limit, flags
// >50-tool LLM context dilution, detects duplicates, and checks mutation exclusions.
func ValidateMCPOperations(schemaSDL, opsDir string, allowMutations bool) (MCPValidateResult, error) {
	res := MCPValidateResult{
		Tools:       []MCPToolReport{},
		Diagnostics: []output.Diagnostic{},
		Warnings:    []output.Diagnostic{},
	}

	entries, err := os.ReadDir(opsDir)
	if err != nil {
		return res, err
	}
	seenNames := make(map[string]string)

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext != ".graphql" && ext != ".gql" {
			continue
		}
		p := filepath.Join(opsDir, e.Name())
		raw, err := os.ReadFile(p)
		if err != nil {
			return res, err
		}
		opSDL := string(raw)
		doc, parseDiags := gql.ParseDocument(opSDL, p)
		if len(parseDiags) > 0 {
			res.Diagnostics = append(res.Diagnostics, parseDiags...)
			continue
		}
		if len(doc.OperationDefinitions) == 0 {
			res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
				File:     p,
				Severity: "error",
				Rule:     "MCP_MISSING_OPERATION",
				Message:  "MCP operation file contains no executable GraphQL operation.",
			})
			continue
		}
		if len(doc.OperationDefinitions) > 1 {
			res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
				File:     p,
				Severity: "error",
				Rule:     "MCP_MULTIPLE_OPERATIONS",
				Message:  fmt.Sprintf("MCP operation file contains %d operations; Cosmo Router MCP requires exactly one operation per file.", len(doc.OperationDefinitions)),
				Hint:     "Split each operation into its own .graphql file.",
			})
			continue
		}

		op := doc.OperationDefinitions[0]
		name := doc.OperationDefinitionNameString(0)
		if name == "" {
			res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
				File:     p,
				Severity: "error",
				Rule:     "MCP_UNNAMED_OPERATION",
				Message:  "Every MCP operation must have an explicit operation name.",
				Hint:     "Give the operation a concise, unique name (<= 64 chars).",
			})
			name = strings.TrimSuffix(e.Name(), ext)
		}

		opType := "query"
		if op.OperationType == ast.OperationTypeMutation {
			opType = "mutation"
			if !allowMutations {
				res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
					File:     p,
					Severity: "error",
					Rule:     "MCP_MUTATION_BLOCKED",
					Message:  fmt.Sprintf("MCP tool %q is a GraphQL mutation, which is disallowed under read-only agent policy.", name),
					Hint:     "Exclude mutations from read-only agent endpoints, or pass --allow-mutations only for explicitly scoped write agents.",
				})
			}
		} else if op.OperationType == ast.OperationTypeSubscription {
			opType = "subscription"
			res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
				File:     p,
				Severity: "error",
				Rule:     "MCP_SUBSCRIPTION_UNSUPPORTED",
				Message:  fmt.Sprintf("MCP tool %q uses a subscription, which cannot be exposed as a request/response MCP tool.", name),
			})
		}

		// Tool name length check (OpenAI & standard tool-calling 64-char limit)
		if len(name) > 64 {
			res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
				File:     p,
				Severity: "error",
				Rule:     "MCP_TOOL_NAME_TOO_LONG",
				Message:  fmt.Sprintf("MCP tool name %q is %d characters (exceeds 64-character cross-model limit).", name, len(name)),
				Hint:     "Shorten the operation name to <= 64 characters using `[a-zA-Z0-9_-]`.",
			})
		}

		if prev, dup := seenNames[name]; dup {
			res.Diagnostics = append(res.Diagnostics, output.Diagnostic{
				File:     p,
				Severity: "error",
				Rule:     "MCP_DUPLICATE_TOOL_NAME",
				Message:  fmt.Sprintf("Duplicate MCP tool name %q (already defined in %s).", name, prev),
			})
		}
		seenNames[name] = p

		validOp := true
		if schemaSDL != "" {
			vr := gql.ValidateOperation(schemaSDL, opSDL, "", false)
			if !vr.Valid {
				validOp = false
				for _, d := range vr.Diagnostics {
					d.File = p
					res.Diagnostics = append(res.Diagnostics, d)
				}
			}
		}

		res.Tools = append(res.Tools, MCPToolReport{
			Name:       name,
			File:       p,
			Operation:  opType,
			Valid:      validOp,
			NameLength: len(name),
		})
	}

	res.ToolCount = len(res.Tools)
	if res.ToolCount > 50 {
		res.Warnings = append(res.Warnings, output.Diagnostic{
			Severity: "warning",
			Rule:     "MCP_TOO_MANY_TOOLS",
			Message:  fmt.Sprintf("MCP server exposes %d tools (>50 recommended cap); LLM tool selection degrades sharply at high tool counts.", res.ToolCount),
			Hint:     "Split tools into focused per-persona / per-agent MCP endpoints backed by tag contracts.",
		})
	}
	res.Valid = len(res.Diagnostics) == 0
	return res, nil
}

// ---------------- Auth Scopes & Token Inspection ----------------

type ScopeEntry struct {
	Coordinate    string     `json:"coordinate"`
	Authenticated bool       `json:"authenticated"`
	Scopes        []string   `json:"scopes,omitempty"`
	ScopeGroups   [][]string `json:"scopeGroups,omitempty"` // OR-of-AND groups from @requiresScopes(scopes: [[...]])
}

type AuthScopesReport struct {
	TotalRootFields      int          `json:"totalRootFields"`
	ProtectedRootFields  int          `json:"protectedRootFields"`
	UnprotectedMutations []string     `json:"unprotectedMutations"`
	Entries              []ScopeEntry `json:"entries"`
}

// InspectAuthScopes audits @authenticated and @requiresScopes coverage across a schema,
// walking both type definitions and type extensions and resolving custom root operation names.
func InspectAuthScopes(sdl, file string) (AuthScopesReport, []output.Diagnostic) {
	rep := AuthScopesReport{UnprotectedMutations: []string{}, Entries: []ScopeEntry{}}
	doc, diags := gql.ParseDocument(sdl, file)
	if len(diags) > 0 {
		return rep, diags
	}
	queryRoot, mutationRoot, subRoot := "Query", "Mutation", "Subscription"
	extractRoots := func(refs []int) {
		for _, r := range refs {
			rt := doc.RootOperationTypeDefinitions[r]
			name := doc.Input.ByteSliceString(rt.NamedType.Name)
			switch rt.OperationType {
			case ast.OperationTypeQuery:
				queryRoot = name
			case ast.OperationTypeMutation:
				mutationRoot = name
			case ast.OperationTypeSubscription:
				subRoot = name
			}
		}
	}
	for i := range doc.SchemaDefinitions {
		extractRoots(doc.SchemaDefinitions[i].RootOperationTypeDefinitions.Refs)
	}
	for i := range doc.SchemaExtensions {
		extractRoots(doc.SchemaExtensions[i].RootOperationTypeDefinitions.Refs)
	}

	// Track type-level @authenticated across both definitions and extensions
	typeAuthed := make(map[string]bool)
	for i := range doc.ObjectTypeDefinitions {
		tn := doc.ObjectTypeDefinitionNameString(i)
		if gql.HasDirective(doc, doc.ObjectTypeDefinitions[i].Directives.Refs, "authenticated") {
			typeAuthed[tn] = true
		}
	}
	for i := range doc.ObjectTypeExtensions {
		tn := doc.ObjectTypeExtensionNameString(i)
		if gql.HasDirective(doc, doc.ObjectTypeExtensions[i].Directives.Refs, "authenticated") {
			typeAuthed[tn] = true
		}
	}

	visitFields := func(tn string, fieldRefs []int) {
		isRoot := tn == queryRoot || tn == mutationRoot || tn == subRoot
		isMut := tn == mutationRoot
		for _, fr := range fieldRefs {
			fn := doc.FieldDefinitionNameString(fr)
			fdirs := doc.FieldDefinitions[fr].Directives.Refs
			// Cosmo Router does not propagate type-level @authenticated on root operation types
			// (Query/Mutation/Subscription) onto individual root fields; require field-level auth on roots.
			authed := (!isRoot && typeAuthed[tn]) || gql.HasDirective(doc, fdirs, "authenticated")
			var scopes []string
			var groups [][]string
			for _, dref := range fdirs {
				if doc.DirectiveNameString(dref) != "requiresScopes" {
					continue
				}
				parsedGroups := extractScopeGroups(doc, dref)
				if len(parsedGroups) > 0 {
					authed = true
					groups = append(groups, parsedGroups...)
					for _, g := range parsedGroups {
						scopes = append(scopes, g...)
					}
				}
			}
			if isRoot {
				rep.TotalRootFields++
				if authed {
					rep.ProtectedRootFields++
				} else if isMut {
					rep.UnprotectedMutations = append(rep.UnprotectedMutations, tn+"."+fn)
				}
			}
			if authed || isMut {
				rep.Entries = append(rep.Entries, ScopeEntry{
					Coordinate:    tn + "." + fn,
					Authenticated: authed,
					Scopes:        scopes,
					ScopeGroups:   groups,
				})
			}
		}
	}

	for i := range doc.ObjectTypeDefinitions {
		visitFields(doc.ObjectTypeDefinitionNameString(i), doc.ObjectTypeDefinitions[i].FieldsDefinition.Refs)
	}
	for i := range doc.ObjectTypeExtensions {
		visitFields(doc.ObjectTypeExtensionNameString(i), doc.ObjectTypeExtensions[i].FieldsDefinition.Refs)
	}
	return rep, nil
}

func extractScopeGroups(doc *ast.Document, dirRef int) [][]string {
	var groups [][]string
	d := doc.Directives[dirRef]
	for _, aref := range d.Arguments.Refs {
		if doc.ArgumentNameString(aref) != "scopes" {
			continue
		}
		val := doc.Arguments[aref].Value
		if val.Kind != ast.ValueKindList {
			continue
		}
		for _, outerRef := range doc.ListValues[val.Ref].Refs {
			ov := doc.Values[outerRef]
			if ov.Kind == ast.ValueKindList {
				var grp []string
				for _, innerRef := range doc.ListValues[ov.Ref].Refs {
					iv := doc.Values[innerRef]
					if iv.Kind == ast.ValueKindString {
						grp = append(grp, doc.StringValueContentString(iv.Ref))
					}
				}
				if len(grp) > 0 {
					groups = append(groups, grp)
				}
			} else if ov.Kind == ast.ValueKindString {
				groups = append(groups, []string{doc.StringValueContentString(ov.Ref)})
			}
		}
	}
	return groups
}

// InspectJWTClaims decodes JWT header/payload offline (without verifying signature)
// to diagnose scope claim encoding (string vs array), alg, kid, and jwk `use` pitfalls.
func InspectJWTClaims(token string) (map[string]any, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) < 2 {
		return nil, fmt.Errorf("invalid JWT format: expected header.payload[.signature]")
	}
	dec := func(seg string) (map[string]any, error) {
		raw, err := base64.RawURLEncoding.DecodeString(seg)
		if err != nil {
			return nil, err
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		return m, nil
	}
	hdr, err := dec(parts[0])
	if err != nil {
		return nil, fmt.Errorf("decode JWT header: %w", err)
	}
	payload, err := dec(parts[1])
	if err != nil {
		return nil, fmt.Errorf("decode JWT payload: %w", err)
	}
	// Normalize scopes from either space-delimited `scope` string or `scp` array
	var scopes []string
	scopeFormat := "none"
	if s, ok := payload["scope"].(string); ok && s != "" {
		scopeFormat = "space-delimited-string"
		scopes = strings.Fields(s)
	} else if arr, ok := payload["scp"].([]any); ok {
		scopeFormat = "array(scp)"
		for _, a := range arr {
			scopes = append(scopes, fmt.Sprint(a))
		}
	} else if arr, ok := payload["scopes"].([]any); ok {
		scopeFormat = "array(scopes)"
		for _, a := range arr {
			scopes = append(scopes, fmt.Sprint(a))
		}
	}
	return map[string]any{
		"header":      map[string]any{"alg": hdr["alg"], "kid": hdr["kid"], "typ": hdr["typ"]},
		"iss":         payload["iss"],
		"aud":         payload["aud"],
		"exp":         payload["exp"],
		"scopeFormat": scopeFormat,
		"scopes":      scopes,
		"scopeCount":  len(scopes),
	}, nil
}

// ---------------- EDFS (Cosmo Streams) Validation ----------------

type EDFSReport struct {
	Valid         bool                `json:"valid"`
	ProvidersUsed []string            `json:"providersUsed"`
	Diagnostics   []output.Diagnostic `json:"diagnostics"`
	Warnings      []output.Diagnostic `json:"warnings"`
}

// ValidateEDFS audits @edfs__* directives in a GraphQL SDL against configured
// router event providers to prevent missing-provider production config failures.
func ValidateEDFS(sdl, file string, routerConfigRaw []byte) EDFSReport {
	rep := EDFSReport{
		ProvidersUsed: []string{},
		Diagnostics:   []output.Diagnostic{},
		Warnings:      []output.Diagnostic{},
	}
	doc, diags := gql.ParseDocument(sdl, file)
	if len(diags) > 0 {
		rep.Diagnostics = append(rep.Diagnostics, diags...)
		return rep
	}

	// broker -> set of configured provider IDs
	configuredByBroker := map[string]map[string]bool{
		"kafka": {},
		"nats":  {},
		"redis": {},
	}
	hasRouterConfig := len(routerConfigRaw) > 0
	if hasRouterConfig {
		var rcfg map[string]any
		if err := yaml.Unmarshal(routerConfigRaw, &rcfg); err != nil {
			rep.Diagnostics = append(rep.Diagnostics, output.Diagnostic{
				File:     file,
				Severity: "error",
				Rule:     "YAML_PARSE_ERROR",
				Message:  "Failed to parse --router-config YAML: " + err.Error(),
			})
			return rep
		}
		if ev, ok := asMap(rcfg["events"]); ok {
			if provs, ok := asMap(ev["providers"]); ok {
				for _, broker := range []string{"kafka", "nats", "redis"} {
					if list, ok := provs[broker].([]any); ok {
						for _, item := range list {
							if im, ok := asMap(item); ok {
								if id := strings.TrimSpace(fmt.Sprint(im["id"])); id != "" && id != "<nil>" {
									configuredByBroker[broker][id] = true
								}
							}
						}
					}
				}
			}
		}
	}

	type edfsSpec struct {
		broker     string
		channelArg string
	}
	allowedEDFS := map[string]edfsSpec{
		"edfs__kafkaSubscribe": {broker: "kafka", channelArg: "topics"},
		"edfs__kafkaPublish":   {broker: "kafka", channelArg: "topic"},
		"edfs__natsSubscribe":  {broker: "nats", channelArg: "subjects"},
		"edfs__natsPublish":    {broker: "nats", channelArg: "subject"},
		"edfs__natsRequest":    {broker: "nats", channelArg: "subject"},
		"edfs__redisSubscribe": {broker: "redis", channelArg: "channels"},
		"edfs__redisPublish":   {broker: "redis", channelArg: "channel"},
	}

	usedSet := make(map[string]bool)
	visitEDFS := func(tn string, fieldRefs []int) {
		for _, fr := range fieldRefs {
			fn := doc.FieldDefinitionNameString(fr)
			f := doc.FieldDefinitions[fr]
			for _, dref := range f.Directives.Refs {
				dn := doc.DirectiveNameString(dref)
				if !strings.HasPrefix(dn, "edfs__") {
					continue
				}
				spec, supported := allowedEDFS[dn]
				if !supported {
					rep.Diagnostics = append(rep.Diagnostics, output.Diagnostic{
						File:       file,
						Coordinate: tn + "." + fn,
						Severity:   "error",
						Rule:       "EDFS_UNSUPPORTED_DIRECTIVE",
						Message:    fmt.Sprintf("Unsupported EDFS directive @%s on %s.%s; Cosmo EDFS supports Kafka, NATS, and Redis directives only.", dn, tn, fn),
						Hint:       "Use @edfs__kafkaSubscribe/Publish, @edfs__natsSubscribe/Publish/Request, or @edfs__redisSubscribe/Publish.",
					})
					continue
				}
				args := gql.DirectiveArgs(doc, dref)
				if strings.TrimSpace(args[spec.channelArg]) == "" {
					rep.Diagnostics = append(rep.Diagnostics, output.Diagnostic{
						File:       file,
						Coordinate: tn + "." + fn,
						Severity:   "error",
						Rule:       "EDFS_MISSING_CHANNEL_ARG",
						Message:    fmt.Sprintf("Directive @%s on %s.%s is missing required argument %q.", dn, tn, fn, spec.channelArg),
						Hint:       fmt.Sprintf("Provide `%s` on @%s (Kafka uses topics/topic, NATS uses subjects/subject, Redis uses channels/channel).", spec.channelArg, dn),
					})
				}
				pid := args["providerId"]
				if pid == "" {
					pid = "default"
				}
				usedSet[pid] = true
				if hasRouterConfig && !configuredByBroker[spec.broker][pid] {
					rep.Diagnostics = append(rep.Diagnostics, output.Diagnostic{
						File:       file,
						Coordinate: tn + "." + fn,
						Severity:   "error",
						Rule:       "EDFS_MISSING_PROVIDER",
						Message:    fmt.Sprintf("Directive @%s on %s.%s references %s providerId %q, which is not configured under router events.providers.%s.", dn, tn, fn, spec.broker, pid, spec.broker),
						Hint:       fmt.Sprintf("Add provider id %q under `events.providers.%s` in router config.yaml before publishing.", pid, spec.broker),
					})
				}
				if tn == "Subscription" {
					retType := gql.TypeString(doc, f.Type)
					namedRet := gql.NamedTypeOf(doc, f.Type)
					if !strings.HasSuffix(retType, "!") {
						rep.Diagnostics = append(rep.Diagnostics, output.Diagnostic{
							File:       file,
							Coordinate: tn + "." + fn,
							Severity:   "error",
							Rule:       "EDFS_NULLABLE_SUBSCRIPTION_ROOT",
							Message:    fmt.Sprintf("Cosmo EDFS subscription root %s.%s returns nullable type %s; Cosmo EDFS requires a non-null entity return type (`Entity!`) and handles stale entities via nullable fields on the entity.", tn, fn, retType),
							Hint:       "Return a non-null entity (`Type!`) on the Subscription root field and keep entity fields nullable for graceful degradation on stale IDs.",
						})
					} else if strings.HasPrefix(retType, "[") || gql.IsBuiltinScalar(namedRet) {
						rep.Diagnostics = append(rep.Diagnostics, output.Diagnostic{
							File:       file,
							Coordinate: tn + "." + fn,
							Severity:   "error",
							Rule:       "EDFS_INVALID_SUBSCRIPTION_RETURN_TYPE",
							Message:    fmt.Sprintf("Cosmo EDFS subscription root %s.%s returns %s; Cosmo EDFS requires a non-null entity object type (not a scalar or list).", tn, fn, retType),
							Hint:       "Return a non-null entity object type (`Entity!`) on the Subscription root field.",
						})
					}
				}
			}
		}
	}
	for i := range doc.ObjectTypeDefinitions {
		visitEDFS(doc.ObjectTypeDefinitionNameString(i), doc.ObjectTypeDefinitions[i].FieldsDefinition.Refs)
	}
	for i := range doc.ObjectTypeExtensions {
		visitEDFS(doc.ObjectTypeExtensionNameString(i), doc.ObjectTypeExtensions[i].FieldsDefinition.Refs)
	}
	for p := range usedSet {
		rep.ProvidersUsed = append(rep.ProvidersUsed, p)
	}
	sort.Strings(rep.ProvidersUsed)
	rep.Valid = len(rep.Diagnostics) == 0
	return rep
}

// ---------------- CI Template Generator ----------------

// RenderCITemplate emits a pinned GitHub Actions or GitLab CI workflow implementing
// the canonical `check -> deploy -> publish` order.
func RenderCITemplate(provider, graphName, namespace, cliVersion, subgraphName, schemaPath string) (string, string, error) {
	if graphName == "" {
		graphName = "my-graph"
	}
	if namespace == "" {
		namespace = "production"
	}
	if cliVersion == "" {
		cliVersion = "1.0.0"
	}
	if subgraphName == "" {
		subgraphName = "my-subgraph"
	}
	if schemaPath == "" {
		schemaPath = "./subgraphs/" + subgraphName + ".graphql"
	}
	const pinnedWGC = "0.90.7"
	switch strings.ToLower(provider) {
	case "github", "github-actions":
		return ".github/workflows/cosmo-schema.yml", fmt.Sprintf(`name: Cosmo Schema Check & Publish
on:
  pull_request:
    paths: ['**/*.graphql', '**/*.gql']
  push:
    branches: [main]
    paths: ['**/*.graphql', '**/*.gql']

env:
  WG_CLI_VERSION: "%s"
  WGC_VERSION: "%s"
  WG_SKILL: "cosmo-schema-ci"
  COSMO_GRAPH: "%s"
  COSMO_NAMESPACE: "%s"
  SUBGRAPH_NAME: "%s"
  SCHEMA_PATH: "%s"

jobs:
  schema-check:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: Run offline pre-check & Cosmo breaking-change check
        env:
          COSMO_API_KEY: ${{ secrets.COSMO_API_KEY }}
        run: |
          npx -y "@wundergraph/skills-cli@${WG_CLI_VERSION}" router compose --dir ./subgraphs --json
          npx -y "wgc@${WGC_VERSION}" subgraph check "$SUBGRAPH_NAME" -n "$COSMO_NAMESPACE" --schema "$SCHEMA_PATH"

  deploy-service:
    if: github.event_name == 'push' && github.ref == 'refs/heads/main'
    needs: [schema-check]
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: Deploy subgraph runtime before publishing schema
        run: |
          echo "Replace this step with your service deployment command (Helm/ArgoCD/Cloud Run/etc.)."

  schema-publish:
    if: github.event_name == 'push' && github.ref == 'refs/heads/main'
    needs: [schema-check, deploy-service]
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: Publish subgraph schema after deploy
        env:
          COSMO_API_KEY: ${{ secrets.COSMO_API_KEY }}
        run: |
          npx -y "wgc@${WGC_VERSION}" subgraph publish "$SUBGRAPH_NAME" -n "$COSMO_NAMESPACE" --schema "$SCHEMA_PATH"
`, cliVersion, pinnedWGC, graphName, namespace, subgraphName, schemaPath), nil
	case "gitlab":
		return ".gitlab-ci-cosmo.yml", fmt.Sprintf(`variables:
  WG_CLI_VERSION: "%s"
  WGC_VERSION: "%s"
  WG_SKILL: "cosmo-schema-ci"
  COSMO_GRAPH: "%s"
  COSMO_NAMESPACE: "%s"
  SUBGRAPH_NAME: "%s"
  SCHEMA_PATH: "%s"

stages:
  - check
  - deploy
  - publish

cosmo_schema_check:
  stage: check
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
      changes: ["**/*.graphql", "**/*.gql"]
    - if: $CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH
      changes: ["**/*.graphql", "**/*.gql"]
  script:
    - npx -y "@wundergraph/skills-cli@${WG_CLI_VERSION}" router compose --dir ./subgraphs --json
    - npx -y "wgc@${WGC_VERSION}" subgraph check "$SUBGRAPH_NAME" -n "$COSMO_NAMESPACE" --schema "$SCHEMA_PATH"

deploy_subgraph_service:
  stage: deploy
  needs: [cosmo_schema_check]
  rules:
    - if: $CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH
      changes: ["**/*.graphql", "**/*.gql"]
  script:
    - echo "Replace this step with your service deployment command."

cosmo_schema_publish:
  stage: publish
  needs: [cosmo_schema_check, deploy_subgraph_service]
  rules:
    - if: $CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH
      changes: ["**/*.graphql", "**/*.gql"]
  script:
    - npx -y "wgc@${WGC_VERSION}" subgraph publish "$SUBGRAPH_NAME" -n "$COSMO_NAMESPACE" --schema "$SCHEMA_PATH"
`, cliVersion, pinnedWGC, graphName, namespace, subgraphName, schemaPath), nil
	default:
		return "", "", fmt.Errorf("unsupported CI provider %q (supported: github, gitlab)", provider)
	}
}

// ---------------- Redacted Support Bundle ----------------

// CreateRedactedBundle collects structurally redacted workspace configs, schema metadata,
// and environment diagnostics into a clean JSON bundle safe to share with support.
func CreateRedactedBundle(cwd string, includeFiles []string, version string, caller output.CallerInfo) (map[string]any, []string, []string) {
	files := make(map[string]string)
	var skipped []string
	var fallbacks []string
	for _, f := range includeFiles {
		safe, err := security.SafePath(cwd, f, false)
		if err != nil {
			skipped = append(skipped, fmt.Sprintf("%s (%v)", f, err))
			continue
		}
		raw, err := os.ReadFile(safe)
		if err != nil {
			skipped = append(skipped, fmt.Sprintf("%s (%v)", f, err))
			continue
		}
		rel, _ := filepath.Rel(cwd, safe)
		redacted, fellBack := security.RedactStructuredFile(rel, string(raw))
		files[rel] = redacted
		if fellBack {
			fallbacks = append(fallbacks, rel)
		}
	}
	return map[string]any{
		"bundleVersion": 1,
		"cliVersion":    version,
		"caller":        caller,
		"envStatus": map[string]bool{
			"COSMO_API_KEY_SET": os.Getenv("COSMO_API_KEY") != "",
			"WG_API_KEY_SET":    os.Getenv("WG_API_KEY") != "",
			"DO_NOT_TRACK":      os.Getenv("DO_NOT_TRACK") != "",
			"WG_OFFLINE":        os.Getenv("WG_OFFLINE") != "",
		},
		"files":                files,
		"skippedFiles":         skipped,
		"textFallbackRedacted": fallbacks,
	}, skipped, fallbacks
}

// ---------------- Embedded Skills Sync, Get & Project Init ----------------

type SkillMeta struct {
	Name          string            `json:"name"`
	Description   string            `json:"description"`
	License       string            `json:"license,omitempty"`
	Compatibility string            `json:"compatibility,omitempty"`
	Metadata      map[string]string `json:"metadata,omitempty"`
	LineCount     int               `json:"lineCount"`
	References    []string          `json:"references,omitempty"`
}

// ListEmbeddedSkills reads all canonical skills compiled into the binary.
func ListEmbeddedSkills(efs embed.FS) ([]SkillMeta, error) {
	entries, err := fs.ReadDir(efs, "skills")
	if err != nil {
		return nil, err
	}
	var out []SkillMeta
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p := "skills/" + e.Name() + "/SKILL.md"
		raw, err := fs.ReadFile(efs, p)
		if err != nil {
			continue
		}
		meta := parseFrontmatter(string(raw))
		if meta.Name == "" {
			meta.Name = e.Name()
		}
		meta.LineCount = strings.Count(string(raw), "\n") + 1
		if refs, err := fs.ReadDir(efs, "skills/"+e.Name()+"/references"); err == nil {
			for _, r := range refs {
				if !r.IsDir() {
					meta.References = append(meta.References, "references/"+r.Name())
				}
			}
			sort.Strings(meta.References)
		}
		out = append(out, meta)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// GetEmbeddedSkill returns the full SKILL.md (or a named reference file) directly
// from the installed binary, eliminating version skew.
func GetEmbeddedSkill(efs embed.FS, name, ref string) (string, error) {
	if err := security.ValidateResourceID("skill", name); err != nil {
		return "", err
	}
	target := "skills/" + name + "/SKILL.md"
	if ref != "" {
		if err := security.ValidateResourceID("ref", ref); err != nil {
			return "", err
		}
		if !strings.HasPrefix(ref, "references/") {
			ref = "references/" + ref
		}
		target = "skills/" + name + "/" + ref
	}
	raw, err := fs.ReadFile(efs, target)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// SyncEmbeddedSkills copies canonical embedded skills into .agents/skills/ and/or
// .claude/skills/ inside cwd, supporting --dry-run previews.
func SyncEmbeddedSkills(efs embed.FS, cwd string, targets []string, dryRun bool) ([]string, error) {
	if len(targets) == 0 {
		targets = []string{".agents/skills", ".claude/skills"}
	}
	var written []string
	err := fs.WalkDir(efs, "skills", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(p, "skills/")
		if rel == "" || strings.HasPrefix(rel, ".") {
			return nil
		}
		data, err := fs.ReadFile(efs, p)
		if err != nil {
			return err
		}
		for _, t := range targets {
			dest, serr := security.SafePath(cwd, filepath.Join(t, rel), false)
			if serr != nil {
				return serr
			}
			relDest, _ := filepath.Rel(cwd, dest)
			written = append(written, relDest)
			if !dryRun {
				if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
					return err
				}
				perm := fs.FileMode(0o644)
				if strings.HasSuffix(dest, ".sh") {
					perm = 0o755
				}
				if err := os.WriteFile(dest, data, perm); err != nil {
					return err
				}
			}
		}
		return nil
	})
	sort.Strings(written)
	return written, err
}

const managedAgentsStart = "<!-- wundergraph-skills:start -->"
const managedAgentsEnd = "<!-- wundergraph-skills:end -->"

// ManagedAgentsBlock returns a compact (<15 line) routing index for user repos,
// using the empirically proven "explore project first, then invoke skill" phrasing.
func ManagedAgentsBlock() string {
	return strings.Join([]string{
		managedAgentsStart,
		"## GraphQL & WunderGraph Cosmo Workflow",
		"- Explore the project first, then activate the matching WunderGraph skill (`.agents/skills/` or `.claude/skills/`).",
		"- Server schemas, Federation v2 & query plans: `graphql-schema-and-federation`",
		"- Client operations, bounded schema slices & codegen: `graphql-client-and-context`",
		"- Server resolvers, N+1 & DataLoader, GraphQL tests: `graphql-server-resolvers`, `graphql-performance-and-dataloader`, `graphql-testing`",
		"- CI checks, Apollo migration, Cosmo Connect, MCP Gateway, Router ops/security, or read-only triage: use the matching `cosmo-*` skill.",
		"- Always verify GraphQL/router edits deterministically with `wg-skills ... --json` before finishing.",
		managedAgentsEnd,
	}, "\n")
}

// UpsertManagedAgentsBlock idempotently inserts or updates the managed block in AGENTS.md.
func UpsertManagedAgentsBlock(cwd string, dryRun bool) (string, bool, error) {
	target, err := security.SafePath(cwd, "AGENTS.md", false)
	if err != nil {
		return "", false, err
	}
	block := ManagedAgentsBlock()
	existing, rerr := os.ReadFile(target)
	var updated string
	if rerr != nil {
		updated = block + "\n"
	} else {
		text := string(existing)
		sIdx := strings.Index(text, managedAgentsStart)
		eIdx := strings.Index(text, managedAgentsEnd)
		if sIdx >= 0 && eIdx > sIdx {
			updated = text[:sIdx] + block + text[eIdx+len(managedAgentsEnd):]
		} else {
			if !strings.HasSuffix(text, "\n") && text != "" {
				text += "\n"
			}
			updated = text + "\n" + block + "\n"
		}
	}
	changed := string(existing) != updated
	if !dryRun && changed {
		if err := os.WriteFile(target, []byte(updated), 0o644); err != nil {
			return "", false, err
		}
	}
	// Ensure Claude Code also picks up the managed AGENTS.md pointer when CLAUDE.md does not exist.
	if claudePath, cerr := security.SafePath(cwd, "CLAUDE.md", false); cerr == nil {
		if _, statErr := os.Stat(claudePath); os.IsNotExist(statErr) && !dryRun {
			_ = os.WriteFile(claudePath, []byte("@AGENTS.md\n"), 0o644)
		}
	}
	return "AGENTS.md", changed, nil
}

func parseFrontmatter(md string) SkillMeta {
	var meta SkillMeta
	if !strings.HasPrefix(md, "---\n") {
		return meta
	}
	rest := md[4:]
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		return meta
	}
	var raw struct {
		Name          string            `yaml:"name"`
		Description   string            `yaml:"description"`
		License       string            `yaml:"license"`
		Compatibility string            `yaml:"compatibility"`
		Metadata      map[string]string `yaml:"metadata"`
	}
	_ = yaml.Unmarshal([]byte(rest[:end]), &raw)
	meta.Name = raw.Name
	meta.Description = strings.TrimSpace(raw.Description)
	meta.License = raw.License
	meta.Compatibility = strings.TrimSpace(raw.Compatibility)
	meta.Metadata = raw.Metadata
	return meta
}
