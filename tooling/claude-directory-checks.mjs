// The skills in the Claude directory edition do not depend on the wg-skills CLI. Each CLI command becomes a
// named check that Claude does with wgc, the project's own tools, or a review, and each skill explains its checks.

export const CHECKS = {
  "router compose": ["composition check", "Compose all subgraph SDL files. If wgc is available, list them in a graph file and use wgc `router compose`, which works locally; otherwise use the project's own composition command. If there is neither, review the SDL files together: a non-key field defined in two subgraphs needs `@shareable` or `@override`, every field named in `@requires` or `@provides` needs `@external`, same-named types and inputs must agree, and every entity must be reachable through a `@key`. For a candidate file, use it in place of the subgraph's current one. For an excluded tag, confirm that no element with that tag is left in the client schema. The client schema is the composed schema without federation directives and `@inaccessible` elements."],
  "router config validate": ["router config check", "Compare every key in the file with the Cosmo Router configuration schema for the router version in use, including its spelling and nesting. Flag unknown or deprecated keys, literal secrets, wildcard or client-supplied identity headers, missing authentication, timeouts under one second, and placeholder subgraph IDs in static execution configs. Starting the router locally with the file confirms the result."],
  "router config render": ["effective config", "Merge the overlay over the base file key by key, and show the merged result with secrets left as placeholders."],
  "router config diff": ["config comparison", "Compare the two files key by key after sorting the keys, and list added, removed, and changed settings without printing secret values."],
  "query validate": ["operation check", "Validate the operation against the client schema with the project's GraphQL library, code generator, or linter. Check that every field and argument exists, variable types match exactly (including custom scalars), required variables are present, and fragments fit their types. Report missing fields by type and name, and whether the operation uses `@defer`."],
  "operations validate": ["operation set check", "Do the operation check for every file in the folder, with the project's GraphQL code generator or linter where it has one, and list the failures by file."],
  "operations hash": ["operation hashes", "Compute the SHA-256 hash of each operation's exact text, as the client sends it, with the project's persisted-operation tooling or a standard hash function."],
  "operations manifest": ["manifest conversion", "Convert the manifest entry by entry into the Cosmo format. Keep each operation's ID, name, and exact text, and confirm that the number of entries matches."],
  "schema lint": ["schema review", "Review the SDL for naming, nullability, input and payload types, unbounded lists, deprecation reasons, and Relay pagination. Use the project's GraphQL linter too if it has one."],
  "schema check": ["breaking-change check", "Compare the base and candidate SDL with the project's schema diff tool, or type by type. Removed fields, types, or enum values, changed field types, and new required arguments or input fields are breaking. New enum values and new union members are dangerous."],
  "subgraph check": ["subgraph change check", "Do the composition check with the candidate in place, or without the subgraph when it is to be deleted, and then the breaking-change check on the changed SDL. For a deletion, also list every `@external` field and entity that depends on that subgraph."],
  plan: ["query plan review", "Trace the operation field by field: note which subgraph owns each field, and count the fetches and the entity hops that must wait for an earlier fetch. If a router is running, use its query plan instead of the estimate."],
  "plan diff": ["query plan comparison", "Do the query plan review for each operation before and after the change, and compare the fetches and entity hops."],
  "feature-flag plan": ["feature-flag check", "Do the composition check for the base graph and again with the feature subgraph in place of its base. Confirm the order: base subgraph published, feature subgraph published, flag created."],
  "diff responses": ["response comparison", "Compare the two JSON files by path, ignoring object key order but not list order. List every missing, extra, or changed value, including `errors`."],
  "graph owners": ["ownership lookup", "Search the subgraph SDL files for each type and field, and list the subgraphs that define it, noting `@external`, `@shareable`, and `@override`."],
  "graph search": ["schema search", "Search the SDL files for the term, show only matching types and fields with their file names, and stop at the limit."],
  "schema fetch": ["bounded schema read", "Read only the definitions of the named types and the types they refer to, up to the given depth. Do not read whole files."],
  "query bisect": ["query reduction", "Remove half of the failing operation's selections, run it again, and keep the half that still fails. Repeat until removing any field makes the failure disappear. Run only queries, never mutations, against a non-production endpoint."],
  "bundle create": ["redacted support bundle", "Copy the listed files into one new local file. Replace every token, key, password, certificate, URL credential, and email address with a placeholder, and have the user inspect it. Never send it anywhere."],
  "auth status": ["access review", "Confirm with the user which organization, namespace, and role the failing command uses. Check only whether the expected credential variables are set; never print their values."],
  "auth test-token": ["token claims review", "Decode the token's header and claims locally, reading it from the named environment variable, and show only `alg`, `kid`, `iss`, `aud`, `exp`, and scopes. Never print the token, and never send it anywhere. Note whether scopes are a space-delimited string or an array."],
  "auth scopes": ["authorization coverage review", "List every root `Mutation` field and every sensitive type or field in the schema, and flag those with neither `@authenticated` nor `@requiresScopes`."],
  doctor: ["environment check", "Check the version of the CLI that fails, and whether the working, home, and temp directories are writable and the network is reachable."],
  "connect openapi-to-sdl": ["SDL draft from OpenAPI", "Read the OpenAPI file and write the SDL: schemas become types, read operations become queries, and write operations become mutations with inputs. Show the draft before saving it."],
  "connect check": ["Connect compatibility check", "Confirm that the schema has no `Subscription` root fields, that every entity has a `@key`, and that a standalone service's routing URL starts with `dns:///` or `static:///`."],
  "connect sdl-to-proto": ["Protobuf generation", "Use wgc `grpc-service generate` on the SDL. It writes the Protobuf file, the mapping, and the lock file. If wgc is not available, tell the user that this step needs it."],
  "mcp validate": ["MCP operation check", "Do the operation check for every file in the folder. Confirm that names are unique and at most 64 characters, that there are at most 50 tools, and that there are no mutations unless the endpoint is meant to write."],
  "edfs validate": ["event provider check", "List every `providerId` used in `@edfs__*` directives and confirm that the router config defines it under `events.providers` for the same broker. Confirm that each directive is a supported one and names its topics, subjects, or channels."],
  "migrate scan": ["migration inventory", "Search the project for subgraph SDL files, Apollo Router config, persisted query manifests, Rover steps in CI, Rhai scripts, coprocessors, and the `@composeDirective` and `@cost` directives. List each with its Cosmo equivalent, or as a gap."],
  "ci init": ["CI workflow draft", "Write a workflow for the provider with path filters, a pinned wgc version, a check on pull requests, and a publish step after deployment. Read credentials from the provider's secret store. Show the draft before saving it."],
};

const OPTIONS = {
  dir: "SDL files in", "out-sdl": "save the composed schema as", "out-client-sdl": "save the client schema as",
  override: "with candidate", "tag-exclude": "excluding tag", file: "for", "router-version": "for router version",
  operation: "operation", "ops-dir": "operations in", "token-env": "from environment variable", "dry-run": "draft only",
  "relay-pagination": "including Relay pagination", "require-mutation-auth": "including every mutation",
  "router-config": "router config", out: "save as", redact: "with secrets replaced", "out-dir": "save in",
  "go-package": "Go package", "routing-url": "routing URL", "apollo-compat": "noting differences from Apollo",
  delete: "deleting", "fail-on-substring": "looking for error text",
};

const NAMES = Object.keys(CHECKS).sort((a, b) => b.length - a.length).join("|");
const USE = new RegExp(`(wgc |rover |wg-skills )?\`(${NAMES})\`(?: \\(((?:[^()\`]|\`[^\`]*\`)*)\\))?`, "g");

export const CLI_OFFER =
  "> **Optional tool:** If a check had to be a review and an exact result matters, you may mention once that WunderGraph's optional wg-skills tool can do it, and that the `wg-skills-cli` skill explains it. Use the tool only if the user asks for it.";

const NOTE = [
  "> **Checks:** The checks named in this skill are steps for Claude, explained under \"How to Do the Checks\". Prefer a real tool the project already has over a review by eye, and tell the user which checks used a tool and which were a review. Never report a review as a tool result.",
  ">",
  "> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.",
  ">",
  CLI_OFFER,
].join("\n");

// Canonical wording about the CLI's exit codes and output. Each entry must still match somewhere.
const WORDING = [
  ["## Step 0: Preflight Check\n\n- Run wg-skills `version`.\n\n", "## Step 0: Before You Start\n\n"],
  ["- Run wg-skills `version`.\n\n", ""],
  ["Run once at the start of the task:\n\n", ""],
  ["If this exits non-zero or reports a version below `1.0.0`, continue with the design rules and pitfalls below, and tell the user which checks (lint, composition, plan diff) did not run. Never claim a schema composes or lints cleanly without running the check, and do not guess flags or simulate composition by hand.", "Never claim that a schema composes cleanly unless a composition tool ran and reported no errors."],
  ["If the CLI is unavailable, still write operations with the rules below, validate them with the project's own codegen or test run, and tell the user that `wg-skills` validation did not run.\n\n", ""],
  ["(optional, offline)", "(optional)"],
  ["Optional offline checks (skip if the CLI is not available, and say so):\n\n", ""],
  ["lint it (skip when the CLI is unavailable):", "review it:"],
  ["(before finishing, when wg-skills is in use)", "(before finishing)"],
  ["Check `data.credentialsStatus` and `data.cliVersion`. Local composition", "Local composition"],
  ["   If exit `3`, fix reported diagnostics and re-run until exit `0`.", "   Fix the reported errors and repeat until there are none."],
  ["   If exit `3`, resolve", "   If it finds errors, resolve"],
  ["   - Exit `0`: composition succeeded; check `warnings[]` for silent hazards (`FED_UNUSED_SHAREABLE_VERSION_FLIP`, `FED_ENTITY_NULL_BUBBLE_RISK`).\n   - Exit `3` (`COMPOSITION_FAILED`): read `error.diagnostics[]` (`subgraph`, `coordinate`, `rule`, `hint`). Never treat exit `3` as a tool crash.\n   - Exit `2` (`UNKNOWN_FLAG` / `MISSING_REQUIRED_FLAG`): run wg-skills `schema router compose`.\n", "   - If it passes, still look for two silent hazards: an unused `@shareable` definition that turns on Federation v2, and entities whose missing items bubble nulls up.\n   - If it fails, note the subgraph, type, field, and rule of each error before editing.\n"],
  ["   - Exit `3` (`CONNECT_VALIDATION_FAILED`): fix `CONNECT_GRPC_ROUTING_URL_SCHEME` (`http://` -> `dns:///`) or remove unsupported `Subscription` root fields (`CONNECT_GRPC_SUBSCRIPTION_UNSUPPORTED`).", "   - If it fails: change an `http://` routing URL to `dns:///`, or remove unsupported `Subscription` root fields."],
  ["so offline preview regenerations preserve", "so later generations preserve"],
  [" Note that wg-skills `connect sdl-to-proto` is an offline pre-check generator with its own lock format; for production Cosmo Router gRPC deployment (`protographic` lock, `mapping.json`, and Go plugin scaffolding), run wgc `grpc-service generate` directly against the SDL.", ""],
  ["(check `homeWritable`, `tmpWritable`, `offlineMode`)", ""],
  ["Run `doctor` and `auth status`. Verify CLI version, `cwdWritable`, `homeWritable`, `offlineMode`, and credential env presence", "Do the environment check and the access review. Verify the CLI version, writable folders, network access, and which credential variables are set"],
  [" / use the static wg-skills binary / pin CLI version", " / pin the CLI version"],
  ["2. Inspect `data.originalFields`, `data.minimalFields`, and `data.minimalQuery`.", "2. Record the original field count, the remaining field count, and the minimal query."],
  ["CLI version (`doctor`)", "CLI version"],
  [" or use the standalone Go `wg-skills` binary which gracefully degrades on read-only home directory", ""],
  ["`scopeFormat` (`space-delimited-string` vs. `array(scp)`)", "the scope format (space-delimited string or `scp` array)"],
  ["   - Exit `3` (`COMPOSITION_FAILED`): fix", "   - If it fails: fix"],
  ["   - Inspect `data.excludedFields[]` and `data.clientSdl` to verify tagged", "   - Read the client schema to verify that tagged"],
  ["- Inspect `data.excludedFields[]` and verify none", "- Verify that none"],
  ["   - Exit `0`: all MCP tools are", "   - It passes when all MCP tools are"],
  ["   - Exit `3` (`MCP_VALIDATION_FAILED`): fix every diagnostic (`MCP_TOOL_NAME_TOO_LONG`, `MCP_MUTATION_BLOCKED`, `MCP_DUPLICATE_TOOL_NAME`, or schema field errors) and re-run until exit `0`.", "   - If it fails: fix every long or duplicate name, unintended mutation, and schema error, and repeat until it passes."],
  ["   - Catches `ROUTER_MCP_OAUTH_VERSION_TOO_OLD` if targeting Router `< 0.308.0`.", "   - Flag MCP OAuth settings if the target router is older than `0.308.0`."],
  ["(`mcp validate` enforces this by default without `allow-mutations`)", "(the MCP operation check flags them)"],
  ["Review `data.subgraphFiles`, `data.findings[]` (especially `severity: \"gap\"` items like Rhai scripts, coprocessors, `@composeDirective`, and `@cost`), `data.roverToWgcMap`, and `data.recommendedRouterConfig`.", "Review the inventory with the user, especially the gaps: Rhai scripts, coprocessors, `@composeDirective`, and `@cost`."],
  ["   - Exit `0`: byte-equivalent JSON structure.\n   - Exit `3` (`RESPONSE_PARITY_FAILED`): inspect exact differing JSON paths in `diagnostics[]` and tune", "   - If the responses differ: inspect each differing path and tune"],
  ["using `data.roverToWgcMap` (or", "with the table in `references/rover-to-wgc-map.md` (or"],
  ["for fast offline pre-checks", "for quick local checks"],
  ["run offline via `wg-skills`", "run locally, with wgc `router compose` and the project's own tools"],
  ["   - Exit `3` (`ROUTER_CONFIG_INVALID`): fix", "   - If it fails: fix"],
  ["exits `0` with zero errors and all warnings reviewed (especially `ROUTER_DUMMY_SUBGRAPH_IDS` and `ROUTER_SUBSECOND_TIMEOUT_WARNING`)", "finds no errors, and review every warning (especially placeholder subgraph IDs and timeouts under one second)"],
  ["   - Exit `3` (`AUTH_COVERAGE_FAILED`): inspect `error.diagnostics[]` for every unprotected `Mutation` root field and add", "   - For every unprotected `Mutation` root field, add"],
  ["   - Exit `3` (`ROUTER_CONFIG_INVALID`): immediately fix `ROUTER_HEADER_SPOOFING_RISK` (never", "   - Fix header spoofing risks first (never"],
  ["headers) and `ROUTER_HARDCODED_EXPORTER_SECRET`.", "headers), then replace hardcoded exporter secrets with placeholders."],
  ["   - Exit `0`: safe to proceed.\n   - Exit `3` (`SCHEMA_BREAKING_CHANGES` or `COMPOSITION_FAILED`): inspect `error.diagnostics[]`.\n", "   - If nothing is reported, it is safe to proceed. Otherwise triage each finding as below.\n"],
  ["and confirm exit `0` and zero `ROUTER_DUMMY_SUBGRAPH_IDS` warnings if shipping static router configs", "and confirm that it passes, with no placeholder subgraph IDs if shipping static router configs"],
  ["confirm zero `ROUTER_DUMMY_SUBGRAPH_IDS` warnings", "confirm that there are no placeholder subgraph IDs"],
  ["pin exact `wg-skills` and `wgc` versions", "pin the exact `wgc` version"],
  ["   - Exit `3` (`EDFS_VALIDATION_FAILED`): fix every `EDFS_MISSING_PROVIDER`, `EDFS_UNSUPPORTED_DIRECTIVE`, or `EDFS_MISSING_CHANNEL_ARG` (a", "   - Fix every missing provider, unsupported directive, and missing channel argument (a"],
  ["Review `data.owners` to see", "Note"],
  ["   - Exit `0`: valid operation + variables; returns deterministic `operationHash` and `usesDefer`.\n   - Exit `3` (`OPERATION_VALIDATION_FAILED`): fix every diagnostic (missing fields, `SCALAR_VARIABLE_MISMATCH`, `VARIABLES_VALIDATION_FAILED`) and re-run until exit `0`.", "   - Fix every missing field, scalar mismatch, and invalid variable, and repeat until it passes."],
  ["reports `\"usesDefer\": true` and exit `0`", "passes and finds `@defer` in the operation"],
  ["when exit `3` reports `FED_*` rules", "when composition fails"],
  ["(offline pre-check before `wgc`)", "(before publishing)"],
  ["(offline Federation v2 pre-check) and confirm exit `0` with zero errors", "and confirm that there are no errors"],
  [" and confirm exit `0`.", " and confirm that it passes."],
  ["   - For authoritative production router execution configs, follow up with wgc `router compose` or wgc `subgraph check`.", "   - For the authoritative production result, follow up with wgc `subgraph check`."],
  ["any heuristic fetch/hop delta from `plan diff`", "any estimated change in fetches or entity hops"],
  ["ONLY when diagnosing `FED_*` composition diagnostics or", "ONLY when diagnosing composition errors or"],
  ["Inspect JWT claims offline with", "Inspect JWT claims locally with"],
  ["run `plan diff` before", "do the query plan comparison before"],
  ["Look for `\"verdict\": \"improved\"` (negative `fetchDelta` or `hopDelta`) and zero `\"regressed\"` operations.", "Look for fewer fetches or entity hops, and no operation that needs more."],
  ["## 1. Reading wg-skills `plan`", "## 1. Reading a Query Plan Review"],
  ["## 2. Comparing Variants Before Shipping (`plan diff`)", "## 2. Comparing Variants Before Shipping"],
  ["- `fetchCount`:", "- Fetches:"],
  ["- `entityHops`:", "- Entity hops:"],
  ["- `subgraphsTouched`:", "- Subgraphs touched:"],
  ["sequential `entityHops`", "sequential entity hops"],
  ["double `entityHops`", "double the entity hops"],
  ["to inspect `fetchCount` and `entityHops`", "to count fetches and entity hops"],
  ["Run a deterministic diff across", "Compare"],
  ["For a single, non-federated schema, pass schema `<schema.graphql>` instead of `dir` to `graph search`, `schema fetch`, `query validate`, and `operations validate`.", "For a single, non-federated schema, do the same checks on that one schema file."],
  ["| Task | Primary Command |", "| Task | Check |"],
  ["| Operational Task | Primary Command |", "| Operational Task | Check |"],
  ["| Task | Command |", "| Task | Check |"],
  ["| Symptom | Diagnostic Command |", "| Symptom | Check |"],
  [" (which structurally scrubs YAML/JSON secrets, URL credentials, PEM blocks, Bearer tokens, JWTs, and emails and warns on any skipped files), then inspect the bundle once before sharing externally", ", then have the user inspect the bundle before sharing it"],
  ["Use token-env `<ENV_VAR>` or `token-stdin`.", "Read it from an environment variable."],
  ["Always pass JWTs via token-env `<ENV_VAR>` or `token-stdin`.", "Always read JWTs from an environment variable."],
  ["collect a redacted bundle via wg-skills `bundle create` (redact) and escalate", "make a redacted support bundle and escalate"],
  ["bundle edge cases with wg-skills `bundle create` (redact)", "put edge cases in a redacted support bundle"],
  ["Route configs through wg-skills `bundle create` (redact)", "Put configs in a redacted support bundle"],
  [" deterministically", ""],
  ["with deterministic validation", "with validated operations"],
  ["to deterministic Protobuf", "to Protobuf"],
  [/\b(?:all |both )?exit `0`/g, (m) => (m.startsWith("all") ? "all pass" : m.startsWith("both") ? "both pass" : "pass")],
  [/ offline(?=[:.)*]|\*\*| \()/g, ""],
];
const usedWording = new Set();

export function replaceCliChecks(md) {
  let out = md.replace(/^> \*\*Using wg-skills:\*\*.*\n>\n> .*$/gm, NOTE);
  WORDING.forEach(([from, to], i) => {
    const next = out.replaceAll(from, to);
    if (next !== out) usedWording.add(i);
    out = next;
  });
  return out
    .replace(/^compatibility: >-\n(?: {2}.*\n)+/m, "")
    .replace(/^ {2}min-cli-version: .*\n/m, "")
    .replace(USE, (whole, tool, name, options) => {
      if (tool === "wgc " || tool === "rover ") return whole;
      if (!tool && !/ /.test(name)) return whole;
      const detail = (options ?? "").replace(/(^|, )([a-z][a-z-]*)(?= `|,|$)/g, (_, sep, key) => sep + (OPTIONS[key] ?? key));
      return `**${CHECKS[name][0]}**${detail ? ` (${detail})` : ""}`;
    })
    .replace(/^( *)- Run \*\*/gm, "$1- Do the **")
    .replace(/\b([Rr])un \*\*/g, (_, r) => `${r === "R" ? "Do" : "do"} the **`)
    .replace(/\b(with|via|[Uu]se|[Aa]dd|[Cc]onfirm|verify|both|and|or|to|only) \*\*(?=(?:[a-z]|CI |MCP |SDL |Connect |Protobuf )[^*]*\*\*)/g, (whole, word, at, all) =>
      new RegExp(`^\\*\\*(?:${Object.values(CHECKS).map(([name]) => name).join("|")})\\*\\*`).test(all.slice(at + word.length + 1)) ? `${word} the **` : whole
    )
    .replace(/`(?:FED|ROUTER|MCP|CONNECT(?:_GRPC)?|EDFS)_((?!TEST_JWT)[A-Z_]+)`/g, (_, code) => code.toLowerCase().replaceAll("_", " "));
}

// Adds the explanations of the checks that the skill or its references name.
export function addCheckGuide(skill, references) {
  const text = [skill, ...references].join("\n");
  const used = new Set();
  let size;
  do {
    size = used.size;
    for (const [name, how] of Object.values(CHECKS)) {
      const named = text.includes(`**${name}**`) || [...used].some((u) => u.how.includes(`the ${name}`));
      if (named && ![...used].some((u) => u.name === name)) used.add({ name, how });
    }
  } while (used.size !== size);
  if (used.size === 0) return skill;
  const guide = ["## How to Do the Checks", "", ...[...used].map((u) => `- **${u.name[0].toUpperCase()}${u.name.slice(1)}:** ${u.how}`), "", ""].join("\n");
  const at = skill.search(/^## (?:References|High-Impact Pitfalls)/m);
  return at < 0 ? `${skill.trimEnd()}\n\n${guide.trimEnd()}\n` : skill.slice(0, at) + guide + skill.slice(at);
}

export const unusedWording = () => WORDING.filter((_, i) => !usedWording.has(i)).map(([from]) => from);
