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
compatibility: >-
  Works offline with wg-skills >= 1.0.0 for migration scanning, config
  validation, operation compatibility, and response diffs.
metadata:
  author: wundergraph
  version: "1.0.0"
  min-cli-version: "1.0.0"
---

# Migrate From Apollo Router / GraphOS to WunderGraph Cosmo

Inventory an existing Apollo (or Hive/AppSync) setup, flag compatibility gaps upfront, translate router config and Rover CI pipelines, prove response parity, and plan a zero-downtime cutover.

## Step 0: Preflight & Automated Workspace Inventory

- Run wg-skills `migrate scan` (dir `.`).

> **Using wg-skills:** The wg-skills checks named in this skill belong to WunderGraph's optional, separately obtained command-line tool (1.0.0 or later). Use it only if it is already available and the user agrees: before the first check in a conversation, say that it is a local WunderGraph tool and what it will check, and ask. Do not obtain or update it yourself. Run each check with the inputs listed, ask for JSON output, and set the environment variable WG_OFFLINE to 1 on every run so that the tool sends and downloads nothing. Use its built-in command reference only to look up syntax. If it is not available or the user declines, continue with the guidance here and tell the user which checks did not run.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.

Review `data.subgraphFiles`, `data.findings[]` (especially `severity: "gap"` items like Rhai scripts, coprocessors, `@composeDirective`, and `@cost`), `data.roverToWgcMap`, and `data.recommendedRouterConfig`.

## Workflow

1. **Test Federation v2 composition locally across all imported subgraphs:**
   - Run wg-skills `router compose` (dir `./subgraphs`, out-client-sdl `./cosmo-client.graphql`).
   If exit `3`, resolve Federation v2 / directive discrepancies (hand off deep SDL fixes to `graphql-schema-and-federation`).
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
     - Run wg-skills `router config validate` (file `./config.yaml`).
3. **Import Apollo Persisted Query manifests preserving custom IDs:**
   - Run wg-skills `operations manifest` (file `./persisted-query-manifest.json`).
4. **Batch-validate client operations against Cosmo's strict validation rules:**
   - Run wg-skills `operations validate` (schema `./cosmo-client.graphql`, ops-dir `./operations`, apollo-compat).
5. **Prove side-by-side response & error-shape parity before cutover:**
   - Run wg-skills `diff responses` (left `./apollo-response.json`, right `./cosmo-response.json`).
   - Exit `0`: byte-equivalent JSON structure.
   - Exit `3` (`RESPONSE_PARITY_FAILED`): inspect exact differing JSON paths in `diagnostics[]` and tune compatibility flags before shifting traffic.
6. **Convert Rover CI steps** using `data.roverToWgcMap` (or generate a fresh pipeline via wg-skills `ci init` (provider `github`, dry-run)).

## High-Impact Pitfalls

- **Wrong compatibility key placement:** Put `subrequest_http_error` under `apollo_router_compatibility_flags`, and put `use_graphql_validation_failed_status` under `apollo_compatibility_flags`. Mixing them prevents Cosmo Router from loading the config.
- **Negative subgraph error locations:** Legacy subgraphs emitting `line: -1, column: -1` fail strict uint parsing unless `subgraph_error_propagation.omit_locations: true` is configured or the router is upgraded.
- **Custom directives (`@composeDirective`) or Rhai scripts:** Never invent fake YAML flags. Verify custom directive retention behavior against your target Cosmo Router/composition version, port simple Rhai rules to declarative YAML or Go router modules, and bundle edge cases with wg-skills `bundle create` (redact).

## References (Load Conditionally, 1 Hop Only)

- Read [references/rover-to-wgc-map.md](references/rover-to-wgc-map.md) ONLY when translating Rover CI scripts or connector subgraphs.
- Read [references/apollo-router-parity.md](references/apollo-router-parity.md) ONLY when debugging error-shape differences, `subrequest_http_error`, or validation discrepancies.
