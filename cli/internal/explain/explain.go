package explain

// Explanation documents a stable error code and how an agent should recover.
type Explanation struct {
	Code        string   `json:"code"`
	ExitCode    int      `json:"exitCode"`
	Category    string   `json:"category"`
	Summary     string   `json:"summary"`
	Remediation []string `json:"remediation"`
}

var Catalog = map[string]Explanation{
	"UNKNOWN_COMMAND": {
		Code:     "UNKNOWN_COMMAND",
		ExitCode: 2,
		Category: "usage",
		Summary:  "The requested subcommand does not exist in this wg-skills version.",
		Remediation: []string{
			"Run `wg-skills commands --json` to list all supported commands.",
			"Check `wg-skills version --json` if a skill expects a newer CLI release.",
		},
	},
	"UNKNOWN_FLAG": {
		Code:     "UNKNOWN_FLAG",
		ExitCode: 2,
		Category: "usage",
		Summary:  "An unrecognized CLI flag was passed. Flags are validated strictly to prevent silent misexecution.",
		Remediation: []string{
			"Inspect `error.didYouMean` or run `wg-skills schema <command> --json` for exact flag names.",
		},
	},
	"MISSING_REQUIRED_FLAG": {
		Code:     "MISSING_REQUIRED_FLAG",
		ExitCode: 2,
		Category: "usage",
		Summary:  "A required flag was omitted in non-interactive execution.",
		Remediation: []string{
			"Pass the required flag explicitly or supply it via `--input <file.json>`.",
		},
	},
	"CONFIRMATION_REQUIRED": {
		Code:     "CONFIRMATION_REQUIRED",
		ExitCode: 2,
		Category: "safety",
		Summary:  "A destructive command requires explicit `--yes` confirmation when run non-interactively.",
		Remediation: []string{
			"Run with `--dry-run --json` first to inspect the exact change plan.",
			"Confirm with the user, then re-run with `--yes`.",
		},
	},
	"COMPOSITION_FAILED": {
		Code:     "COMPOSITION_FAILED",
		ExitCode: 3,
		Category: "federation",
		Summary:  "Federation v1/v2 composition detected one or more schema errors across subgraphs.",
		Remediation: []string{
			"Inspect `error.diagnostics[]` for exact `subgraph`, `coordinate`, and `rule`.",
			"Check for `FED_UNUSED_SHAREABLE_VERSION_FLIP`, `FED_INPUT_OPTIONAL_FIELD_DROP`, `FED_NON_SHAREABLE_COLLISION`, or `FED_REQUIRES_MISSING_EXTERNAL`.",
			"Fix the owning subgraph SDL and re-run `wg-skills router compose --dir <dir> --json` until exit code 0.",
		},
	},
	"SCHEMA_BREAKING_CHANGES": {
		Code:     "SCHEMA_BREAKING_CHANGES",
		ExitCode: 3,
		Category: "schema-ci",
		Summary:  "Candidate schema introduces breaking changes relative to the base schema.",
		Remediation: []string{
			"Distinguish true breaks (removed fields/types/enum values) from dangerous warnings (`ENUM_VALUE_ADDED`).",
			"Use staged `@inaccessible` / `@deprecated` transitions or apply a scoped override after confirming zero active client traffic.",
		},
	},
	"OPERATION_VALIDATION_FAILED": {
		Code:     "OPERATION_VALIDATION_FAILED",
		ExitCode: 3,
		Category: "client",
		Summary:  "One or more GraphQL client operations failed validation against the target schema.",
		Remediation: []string{
			"Run `wg-skills graph search --query <term> --json` or `wg-skills schema fetch --type <T> --depth 2 --json` to inspect actual fields.",
			"For `SCALAR_VARIABLE_MISMATCH`, update the variable declaration from `String` to the exact custom scalar (e.g. `DateTime`).",
		},
	},
	"ROUTER_CONFIG_INVALID": {
		Code:     "ROUTER_CONFIG_INVALID",
		ExitCode: 3,
		Category: "router",
		Summary:  "Cosmo Router YAML configuration failed schema, security, or version compatibility validation.",
		Remediation: []string{
			"Fix unknown keys (e.g. `apollo_router_compatibility_flags`, `apollo_compatibility_flags`, `websocket`), replace hardcoded exporter secrets with `${ENV_VAR}`, and remove wildcard/spoofable header propagation rules.",
			"Keep `${ENV_VAR}` placeholders. For `ROUTER_QUOTED_ENV_PLACEHOLDER`, only remove the quotes: the router substitutes variables before it parses the YAML, so a quoted boolean or number is read as text.",
		},
	},
	"CONNECT_VALIDATION_FAILED": {
		Code:     "CONNECT_VALIDATION_FAILED",
		ExitCode: 3,
		Category: "connect",
		Summary:  "Cosmo Connect gRPC subgraph failed routing-URL or feature-compatibility validation.",
		Remediation: []string{
			"Use `dns:///host:port` (not `http://`) for standalone gRPC subgraphs.",
			"Move GraphQL subscriptions out of gRPC Connect subgraphs into Cosmo Streams (EDFS).",
		},
	},
	"MCP_VALIDATION_FAILED": {
		Code:     "MCP_VALIDATION_FAILED",
		ExitCode: 3,
		Category: "mcp",
		Summary:  "MCP operation catalog violated naming, schema, duplicate, or read-only mutation policy rules.",
		Remediation: []string{
			"Keep operation names <= 64 chars, unique, valid against the schema, and exclude mutations on read-only agent endpoints.",
		},
	},
	"EDFS_VALIDATION_FAILED": {
		Code:     "EDFS_VALIDATION_FAILED",
		ExitCode: 3,
		Category: "streams",
		Summary:  "EDFS directives reference missing router event providers or invalid subscription configurations.",
		Remediation: []string{
			"Declare matching `providerId` entries under `events.providers` in router `config.yaml` for every environment.",
		},
	},
	"AUTH_REQUIRED": {
		Code:     "AUTH_REQUIRED",
		ExitCode: 4,
		Category: "auth",
		Summary:  "Missing or invalid credentials for the requested operation.",
		Remediation: []string{
			"Run `wg-skills auth status --json` to inspect configured environment variables.",
			"Set `COSMO_API_KEY` or `WG_API_KEY` via environment variable (never pass raw secrets as CLI flag values).",
		},
	},
	"SKILL_NOT_FOUND": {
		Code:     "SKILL_NOT_FOUND",
		ExitCode: 5,
		Category: "skills",
		Summary:  "The requested skill or reference file does not exist in this binary.",
		Remediation: []string{
			"Run `wg-skills skills list --json` to view available skills and their 1-hop references.",
		},
	},
	"SKILL_DIGEST_MISMATCH": {
		Code:     "SKILL_DIGEST_MISMATCH",
		ExitCode: 3,
		Category: "security",
		Summary:  "A downloaded skill archive failed SHA-256 verification against the published discovery index.",
		Remediation: []string{
			"Do not bypass digest verification; retry once to rule out a truncated download.",
			"Verify `WG_SKILLS_INDEX_URL` points to an official WunderGraph release mirror.",
		},
	},
	"NETWORK_UNAVAILABLE": {
		Code:     "NETWORK_UNAVAILABLE",
		ExitCode: 6,
		Category: "network",
		Summary:  "A network request failed or was skipped because offline/sandbox mode is active.",
		Remediation: []string{
			"All local GraphQL validation, composition, and embedded `skills sync` commands work offline.",
			"Retry when network access is available, or disable remote checks with `WG_NO_AUTO_UPDATE=1`.",
		},
	},
}

func Lookup(code string) (Explanation, bool) {
	e, ok := Catalog[code]
	return e, ok
}
