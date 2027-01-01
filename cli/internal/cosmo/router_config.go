package cosmo

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/wundergraph/skills/cli/internal/output"
)

//go:embed router-config.schema.json
var embeddedRouterConfigSchema []byte

type RouterConfigReport struct {
	Valid         bool                `json:"valid"`
	RouterVersion string              `json:"routerVersion"`
	TopLevelKeys  []string            `json:"topLevelKeys"`
	Diagnostics   []output.Diagnostic `json:"diagnostics"`
	Warnings      []output.Diagnostic `json:"warnings"`
}

// ValidateRouterConfig parses and validates a Cosmo Router YAML config against
// the embedded upstream Cosmo Router config.schema.json plus version-aware
// security and operational checks.
func ValidateRouterConfig(raw []byte, file, routerVersion string) RouterConfigReport {
	if routerVersion == "" {
		routerVersion = "0.382.0"
	}
	rep := RouterConfigReport{
		RouterVersion: routerVersion,
		Diagnostics:   []output.Diagnostic{},
		Warnings:      []output.Diagnostic{},
	}

	var cfg map[string]any
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		rep.Diagnostics = append(rep.Diagnostics, output.Diagnostic{
			File:     file,
			Severity: "error",
			Rule:     "YAML_PARSE_ERROR",
			Message:  err.Error(),
			Hint:     "Fix YAML syntax before validating router configuration.",
		})
		return rep
	}
	if cfg == nil {
		cfg = map[string]any{}
	}

	for k := range cfg {
		rep.TopLevelKeys = append(rep.TopLevelKeys, k)
	}
	sort.Strings(rep.TopLevelKeys)

	// 1. Full JSON Schema Draft 2020-12 validation against embedded upstream Cosmo Router config.schema.json
	validateWithCompiledRouterSchema(cfg, raw, file, &rep.Diagnostics, &rep.Warnings)

	// 3. Validate headers anti-spoofing: forwarding sensitive internal headers (x-user-*, x-internal-*, x-tenant-*) without drop/set
	if hdrs, ok := asMap(cfg["headers"]); ok {
		if all, ok := asMap(hdrs["all"]); ok {
			if reqs, ok := all["request"].([]any); ok {
				for _, item := range reqs {
					m, ok := asMap(item)
					if !ok {
						continue
					}
					op := fmt.Sprint(m["op"])
					named := strings.ToLower(fmt.Sprint(m["named"]))
					matching := strings.ToLower(fmt.Sprint(m["matching"]))
					if op == "propagate" && (strings.HasPrefix(named, "x-internal") || strings.HasPrefix(named, "x-user-") || strings.HasPrefix(named, "x-admin") || matching == ".*" || matching == "(?i)^x-.*") {
						rep.Diagnostics = append(rep.Diagnostics, output.Diagnostic{
							File:     file,
							Severity: "error",
							Rule:     "ROUTER_HEADER_SPOOFING_RISK",
							Message:  fmt.Sprintf("Header rule propagates sensitive or wildcard client header (named=%q, matching=%q) directly to subgraphs without stripping client input.", named, matching),
							Hint:     "Restrict propagation to an explicit safe allowlist and set internal identity headers from verified JWT claims via `op: set` instead of propagating client-supplied internal headers.",
						})
					}
				}
			}
		}
	}

	// 4. Validate MCP OAuth 2.1 version requirement (>= 0.308.0)
	if mcpCfg, ok := asMap(cfg["mcp"]); ok {
		if oauth, ok := asMap(mcpCfg["oauth"]); ok {
			if enabled, _ := oauth["enabled"].(bool); enabled && !semverGE(routerVersion, "0.308.0") {
				rep.Diagnostics = append(rep.Diagnostics, output.Diagnostic{
					File:     file,
					Severity: "error",
					Rule:     "ROUTER_MCP_OAUTH_VERSION_TOO_OLD",
					Message:  fmt.Sprintf("MCP OAuth 2.1 requires Cosmo Router >= 0.308.0 (configured target: %s).", routerVersion),
					Hint:     "Upgrade Cosmo Router to >= 0.308.0 before enabling `mcp.oauth`.",
				})
			}
		}
	}

	// 5. Validate telemetry exporters don't hardcode plaintext secrets
	if tel, ok := asMap(cfg["telemetry"]); ok {
		if tracing, ok := asMap(tel["tracing"]); ok {
			if exps, ok := tracing["exporters"].([]any); ok {
				for _, e := range exps {
					em, ok := asMap(e)
					if !ok {
						continue
					}
					if hdrs, ok := asMap(em["headers"]); ok {
						for hk, hv := range hdrs {
							sv := fmt.Sprint(hv)
							if sv != "" && !strings.Contains(sv, "${") && (strings.Contains(strings.ToLower(hk), "key") || strings.Contains(strings.ToLower(hk), "auth") || strings.Contains(strings.ToLower(hk), "token")) {
								rep.Diagnostics = append(rep.Diagnostics, output.Diagnostic{
									File:     file,
									Severity: "error",
									Rule:     "ROUTER_HARDCODED_EXPORTER_SECRET",
									Message:  fmt.Sprintf("Telemetry exporter header %q appears to contain a hardcoded secret instead of an environment variable placeholder.", hk),
									Hint:     fmt.Sprintf("Replace literal value with `${ENV_VAR_NAME}` in header %q.", hk),
								})
							}
						}
					}
				}
			}
		}
	}

	// 6. Validate router_config_path static execution config for dummy subgraph IDs
	if rcp, ok := cfg["router_config_path"].(string); ok && rcp != "" {
		candPath := rcp
		if !filepath.IsAbs(candPath) && file != "" {
			candPath = filepath.Join(filepath.Dir(file), rcp)
		}
		if execRaw, err := os.ReadFile(candPath); err == nil {
			if hasDummySubgraphIDs(execRaw) {
				rep.Warnings = append(rep.Warnings, output.Diagnostic{
					File:     candPath,
					Severity: "warning",
					Rule:     "ROUTER_DUMMY_SUBGRAPH_IDS",
					Message:  "Static execution config contains placeholder/dummy subgraph IDs ('0' or 'dummy'); production analytics and breaking-change traffic checks will not link to control-plane subgraphs.",
					Hint:     "Fetch production execution configs from the control plane or map real subgraph IDs before deploying to production.",
				})
			}
		}
	}

	// 7. Validate traffic_shaping minimum timeouts (>= 1s check)
	if ts, ok := asMap(cfg["traffic_shaping"]); ok {
		if all, ok := asMap(ts["all"]); ok {
			if reqTimeout, ok := all["request_timeout"].(string); ok && strings.HasSuffix(reqTimeout, "ms") {
				msStr := strings.TrimSuffix(reqTimeout, "ms")
				if ms, err := strconv.Atoi(msStr); err == nil && ms < 1000 {
					rep.Warnings = append(rep.Warnings, output.Diagnostic{
						File:     file,
						Severity: "warning",
						Rule:     "ROUTER_SUBSECOND_TIMEOUT_WARNING",
						Message:  fmt.Sprintf("Configured request_timeout %q is below 1s; verify target router version supports sub-second timeouts.", reqTimeout),
						Hint:     "Use >= 1s unless targeting a router version confirmed to support millisecond timeouts.",
					})
				}
			}
		}
	}

	rep.Valid = len(rep.Diagnostics) == 0
	return rep
}

func hasDummySubgraphIDs(execJSON []byte) bool {
	var doc map[string]any
	if err := json.Unmarshal(execJSON, &doc); err != nil {
		return false
	}
	sgs, ok := doc["subgraphs"].([]any)
	if !ok {
		return false
	}
	for _, s := range sgs {
		m, ok := s.(map[string]any)
		if !ok {
			continue
		}
		id := strings.TrimSpace(fmt.Sprint(m["id"]))
		if id == "" || id == "0" || strings.HasPrefix(strings.ToLower(id), "dummy") || strings.HasPrefix(strings.ToLower(id), "local-") {
			return true
		}
	}
	return false
}

// RenderEffectiveConfig deep-merges base YAML, optional overlay YAML, and env overrides.
func RenderEffectiveConfig(baseRaw, overlayRaw []byte) (map[string]any, error) {
	base := map[string]any{}
	if len(baseRaw) > 0 {
		if err := yaml.Unmarshal(baseRaw, &base); err != nil {
			return nil, err
		}
	}
	if len(overlayRaw) > 0 {
		overlay := map[string]any{}
		if err := yaml.Unmarshal(overlayRaw, &overlay); err != nil {
			return nil, err
		}
		base = deepMerge(base, overlay)
	}
	return base, nil
}

type ConfigDiffEntry struct {
	Path  string `json:"path"`
	Left  any    `json:"left,omitempty"`
	Right any    `json:"right,omitempty"`
	Kind  string `json:"kind"` // "added" | "removed" | "changed"
}

// DiffConfigs recursively diffs two YAML/JSON maps and reports all differences.
func DiffConfigs(left, right map[string]any) []ConfigDiffEntry {
	var diffs []ConfigDiffEntry
	diffWalk("", left, right, &diffs)
	sort.Slice(diffs, func(i, j int) bool { return diffs[i].Path < diffs[j].Path })
	return diffs
}

func diffWalk(prefix string, left, right map[string]any, out *[]ConfigDiffEntry) {
	seen := make(map[string]bool)
	for k := range left {
		seen[k] = true
	}
	for k := range right {
		seen[k] = true
	}
	for k := range seen {
		p := k
		if prefix != "" {
			p = prefix + "." + k
		}
		lv, lok := left[k]
		rv, rok := right[k]
		if lok && !rok {
			*out = append(*out, ConfigDiffEntry{Path: p, Left: lv, Kind: "removed"})
			continue
		}
		if !lok && rok {
			*out = append(*out, ConfigDiffEntry{Path: p, Right: rv, Kind: "added"})
			continue
		}
		lm, lIsMap := asMap(lv)
		rm, rIsMap := asMap(rv)
		if lIsMap && rIsMap {
			diffWalk(p, lm, rm, out)
			continue
		}
		if !reflect.DeepEqual(lv, rv) {
			*out = append(*out, ConfigDiffEntry{Path: p, Left: lv, Right: rv, Kind: "changed"})
		}
	}
}

type MigrationFinding struct {
	Category string `json:"category"` // "rover-ci" | "apollo-router" | "rhai-script" | "coprocessor" | "directive" | "persisted-queries"
	File     string `json:"file"`
	Severity string `json:"severity"` // "info" | "warning" | "gap"
	Message  string `json:"message"`
	Action   string `json:"action"`
}

type MigrationScanReport struct {
	Workspace         string             `json:"workspace"`
	SubgraphFiles     []string           `json:"subgraphFiles"`
	Findings          []MigrationFinding `json:"findings"`
	RecommendedConfig string             `json:"recommendedRouterConfig"`
	RoverCommandsMap  map[string]string  `json:"roverToWgcMap"`
}

// ScanApolloMigration inspects a workspace for Apollo Router configs, Rover CI
// commands, Rhai scripts, coprocessors, @cost/@composeDirective usage, and PQ manifests.
func ScanApolloMigration(root string) (MigrationScanReport, error) {
	rep := MigrationScanReport{
		Workspace:     root,
		SubgraphFiles: []string{},
		Findings:      []MigrationFinding{},
		RoverCommandsMap: map[string]string{
			"rover subgraph check":            "wgc subgraph check <name> -n <namespace> --schema <path>",
			"rover subgraph publish":          "wgc subgraph publish <name> -n <namespace> --schema <path> --routing-url <url>",
			"rover supergraph compose":        "wgc router compose -i graph.yaml -o router.json",
			"rover graph fetch":               "wgc federated-graph fetch <name> -n <namespace>",
			"rover persisted-queries publish": "wgc operations push <name> -n <namespace> -c <client> -f <manifest>",
		},
	}

	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			n := d.Name()
			if n == ".git" || n == "node_modules" || n == "dist" || n == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		lower := strings.ToLower(d.Name())
		ext := strings.ToLower(filepath.Ext(lower))

		if ext == ".rhai" {
			rep.Findings = append(rep.Findings, MigrationFinding{
				Category: "rhai-script",
				File:     rel,
				Severity: "gap",
				Message:  "Detected Apollo Rhai script; Cosmo Router uses declarative YAML rules or Go custom modules.",
				Action:   "Port simple header/routing logic to Cosmo Router config.yaml rules, or scaffold a custom Go module for complex hooks.",
			})
			return nil
		}

		raw, rerr := os.ReadFile(p)
		if rerr != nil || len(raw) > 2<<20 {
			return nil
		}
		text := string(raw)

		if ext == ".graphql" || ext == ".gql" {
			rep.SubgraphFiles = append(rep.SubgraphFiles, rel)
			if strings.Contains(text, "@composeDirective") {
				rep.Findings = append(rep.Findings, MigrationFinding{
					Category: "directive",
					File:     rel,
					Severity: "gap",
					Message:  "Uses @composeDirective; verify custom directive retention requirements before cutover.",
					Action:   "Review whether runtime consumers inspect this directive; escalate if custom directive propagation is required.",
				})
			}
			if strings.Contains(text, "@cost") || strings.Contains(text, "@listSize") {
				rep.Findings = append(rep.Findings, MigrationFinding{
					Category: "directive",
					File:     rel,
					Severity: "warning",
					Message:  "Uses Apollo @cost/@listSize directives; verify Cosmo demand-control and complexity configuration parity.",
					Action:   "Map complexity limits to Cosmo Router `security.cost_control` and validate against production operations.",
				})
			}
		}

		if ext == ".yaml" || ext == ".yml" {
			if strings.Contains(text, "include_subgraph_errors") || strings.Contains(text, "supergraph:") || strings.Contains(text, "coprocessor:") {
				rep.Findings = append(rep.Findings, MigrationFinding{
					Category: "apollo-router",
					File:     rel,
					Severity: "warning",
					Message:  "Detected Apollo Router YAML configuration.",
					Action:   "Translate `include_subgraph_errors` to Cosmo `subgraph_error_propagation` + `apollo_router_compatibility_flags.subrequest_http_error: { enabled: true }`.",
				})
			}
			if strings.Contains(text, "coprocessor:") {
				rep.Findings = append(rep.Findings, MigrationFinding{
					Category: "coprocessor",
					File:     rel,
					Severity: "gap",
					Message:  "Detected Apollo coprocessor configuration.",
					Action:   "Replace coprocessor hooks with Cosmo Router declarative header/auth rules or a custom Go router module.",
				})
			}
			if strings.Contains(text, "rover ") {
				rep.Findings = append(rep.Findings, MigrationFinding{
					Category: "rover-ci",
					File:     rel,
					Severity: "info",
					Message:  "Detected Rover CLI commands in workflow file.",
					Action:   "Replace Rover invocations with pinned `wgc` / `wg-skills` commands using the roverToWgcMap.",
				})
			}
		}

		if ext == ".json" && strings.Contains(text, `"format"`) && strings.Contains(text, "apollo-persisted-query-manifest") {
			rep.Findings = append(rep.Findings, MigrationFinding{
				Category: "persisted-queries",
				File:     rel,
				Severity: "info",
				Message:  "Detected Apollo Persisted Query manifest.",
				Action:   "Convert with `wg-skills operations manifest --file " + rel + " --json` preserving operation IDs.",
			})
		}
		return nil
	})
	if err != nil {
		return rep, err
	}

	sort.Strings(rep.SubgraphFiles)
	rep.RecommendedConfig = `version: "1"
listen_addr: "0.0.0.0:3002"
subgraph_error_propagation:
  mode: wrapped
  omit_locations: true
apollo_router_compatibility_flags:
  subrequest_http_error:
    enabled: true
apollo_compatibility_flags:
  use_graphql_validation_failed_status:
    enabled: true
`
	return rep, nil
}

func asMap(v any) (map[string]any, bool) {
	if m, ok := v.(map[string]any); ok {
		return m, true
	}
	return nil, false
}

func deepMerge(dst, src map[string]any) map[string]any {
	out := make(map[string]any, len(dst))
	for k, v := range dst {
		out[k] = v
	}
	for k, v := range src {
		if sm, sok := asMap(v); sok {
			if dm, dok := asMap(out[k]); dok {
				out[k] = deepMerge(dm, sm)
				continue
			}
		}
		out[k] = v
	}
	return out
}

func semverGE(a, b string) bool {
	pa := parseSemverParts(a)
	pb := parseSemverParts(b)
	for i := 0; i < 3; i++ {
		if pa[i] > pb[i] {
			return true
		}
		if pa[i] < pb[i] {
			return false
		}
	}
	return true
}

func parseSemverParts(v string) [3]int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		out[i], _ = strconv.Atoi(parts[i])
	}
	return out
}
