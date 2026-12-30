---
name: cosmo-migrate-from-apollo
description: >-
  Migrate a GraphQL supergraph, router configuration, persisted query manifests,
  Rhai scripts/coprocessors, and Rover CI workflows from Apollo GraphOS/Router,
  Hive, or AppSync to WunderGraph Cosmo. Use when estimating migration effort,
  mapping directives, configuring Apollo compatibility flags, or running
  side-by-side response parity checks. Do not use for greenfield Cosmo setup
  (use cosmo-quickstart) or routine Cosmo CI checks (use cosmo-schema-ci).
license: Apache-2.0
metadata:
  author: wundergraph
  version: "1.0.0"
---

# Migrate From Apollo Router / GraphOS to WunderGraph Cosmo

Inventory an existing Apollo (or Hive/AppSync) setup, flag compatibility gaps upfront, translate router config and Rover CI pipelines, prove response parity, and plan a zero-downtime cutover.

## Step 0: Preflight & Automated Workspace Inventory

- Do the **migration inventory** (SDL files in `.`).

> **Checks:** The checks named in this skill are steps for Claude, explained under "How to Do the Checks". Prefer a real tool the project already has over a review by eye, and tell the user which checks used a tool and which were a review. Never report a review as a tool result.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.
>
> **Optional tool:** If a check had to be a review and an exact result matters, you may mention once that WunderGraph's optional wg-skills tool can do it, and that the `wg-skills-cli` skill explains it. Use the tool only if the user asks for it.

Review the inventory with the user, especially the gaps: Rhai scripts, coprocessors, `@composeDirective`, and `@cost`.

## Workflow

1. **Test Federation v2 composition locally across all imported subgraphs:**
   - Do the **composition check** (SDL files in `./subgraphs`, save the client schema as `./cosmo-client.graphql`).
   If it finds errors, resolve Federation v2 / directive discrepancies (hand off deep SDL fixes to `graphql-schema-and-federation`).
2. **Translate Apollo Router YAML to Cosmo Router `config.yaml` and validate:**
   - Enable Apollo-parity top-level subgraph HTTP error propagation and validation status codes via:
     ```yaml
     subgraph_error_propagation:
       mode: wrapped
       omit_locations: true
     apollo_router_compatibility_flags:
       subrequest_http_error:
         enabled: true
     apollo_compatibility_flags:
       use_graphql_validation_failed_status:
         enabled: true
     ```
   - Validate with:
     - Do the **router config check** (for `./config.yaml`).
3. **Import Apollo Persisted Query manifests preserving custom IDs:**
   - Do the **manifest conversion** (for `./persisted-query-manifest.json`).
4. **Batch-validate client operations against Cosmo's strict validation rules:**
   - Do the **operation set check** (schema `./cosmo-client.graphql`, operations in `./operations`, noting differences from Apollo).
5. **Prove side-by-side response & error-shape parity before cutover:**
   - Do the **response comparison** (left `./apollo-response.json`, right `./cosmo-response.json`).
   - If the responses differ: inspect each differing path and tune compatibility flags before shifting traffic.
6. **Convert Rover CI steps** with the table in `references/rover-to-wgc-map.md` (or generate a fresh pipeline via the **CI workflow draft** (provider `github`, draft only)).

## How to Do the Checks

- **Composition check:** Compose all subgraph SDL files. If wgc is available, list them in a graph file and use wgc `router compose`, which works locally; otherwise use the project's own composition command. If there is neither, review the SDL files together: a non-key field defined in two subgraphs needs `@shareable` or `@override`, every field named in `@requires` or `@provides` needs `@external`, same-named types and inputs must agree, and every entity must be reachable through a `@key`. For a candidate file, use it in place of the subgraph's current one. For an excluded tag, confirm that no element with that tag is left in the client schema. The client schema is the composed schema without federation directives and `@inaccessible` elements.
- **Router config check:** Compare every key in the file with the Cosmo Router configuration schema for the router version in use, including its spelling and nesting. Flag unknown or deprecated keys, literal secrets, wildcard or client-supplied identity headers, missing authentication, timeouts under one second, and placeholder subgraph IDs in static execution configs. Starting the router locally with the file confirms the result.
- **Operation set check:** Do the operation check for every file in the folder, with the project's GraphQL code generator or linter where it has one, and list the failures by file.
- **Manifest conversion:** Convert the manifest entry by entry into the Cosmo format. Keep each operation's ID, name, and exact text, and confirm that the number of entries matches.
- **Response comparison:** Compare the two JSON files by path, ignoring object key order but not list order. List every missing, extra, or changed value, including `errors`.
- **Migration inventory:** Search the project for subgraph SDL files, Apollo Router config, persisted query manifests, Rover steps in CI, Rhai scripts, coprocessors, and the `@composeDirective` and `@cost` directives. List each with its Cosmo equivalent, or as a gap.
- **CI workflow draft:** Write a workflow for the provider with path filters, a pinned wgc version, a check on pull requests, and a publish step after deployment. Read credentials from the provider's secret store. Show the draft before saving it.
- **Operation check:** Validate the operation against the client schema with the project's GraphQL library, code generator, or linter. Check that every field and argument exists, variable types match exactly (including custom scalars), required variables are present, and fragments fit their types. Report missing fields by type and name, and whether the operation uses `@defer`.

## High-Impact Pitfalls

- **Wrong compatibility key placement:** Put `subrequest_http_error` under `apollo_router_compatibility_flags`, and put `use_graphql_validation_failed_status` under `apollo_compatibility_flags`. Mixing them prevents Cosmo Router from loading the config.
- **Negative subgraph error locations:** Legacy subgraphs emitting `line: -1, column: -1` fail strict uint parsing unless `subgraph_error_propagation.omit_locations: true` is configured or the router is upgraded.
- **Custom directives (`@composeDirective`) or Rhai scripts:** Never invent fake YAML flags. Verify custom directive retention behavior against your target Cosmo Router/composition version, port simple Rhai rules to declarative YAML or Go router modules, and put edge cases in a redacted support bundle.

## References (Load Conditionally, 1 Hop Only)

- Read [references/rover-to-wgc-map.md](references/rover-to-wgc-map.md) ONLY when translating Rover CI scripts or connector subgraphs.
- Read [references/apollo-router-parity.md](references/apollo-router-parity.md) ONLY when debugging error-shape differences, `subrequest_http_error`, or validation discrepancies.
