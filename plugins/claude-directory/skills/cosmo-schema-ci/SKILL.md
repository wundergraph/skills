---
name: cosmo-schema-ci
description: >-
  Set up, fix, and operate CI/CD schema check and publish pipelines for
  WunderGraph Cosmo (GitHub Actions, GitLab, Jenkins), triage breaking-change
  findings vs false positives, apply scoped overrides, stage multi-subgraph
  rollouts, and verify production execution config IDs. Use when configuring CI
  pipelines or resolving failed PR schema checks. Do not use for federation
  composition bugs (use graphql-schema-and-federation) or CLI 403/auth crashes
  (use cosmo-doctor).
license: Apache-2.0
compatibility: >-
  Works offline for local checks, schema diffs, and CI scaffolding with
  wg-skills >= 1.0.0; pairs with pinned wgc in CI for control-plane publishing.
metadata:
  author: wundergraph
  version: "1.0.0"
  min-cli-version: "1.0.0"
---

# Cosmo Schema CI/CD Pipelines & Breaking-Change Triage

Automate PR schema checks, enforce safe `check -> deploy -> publish` ordering, distinguish real client breaks from safe false positives, and protect production analytics linkage.

## Step 0: Preflight Check

- Run wg-skills `version`.

> **Using wg-skills:** The wg-skills checks named in this skill belong to WunderGraph's optional, separately obtained command-line tool (1.0.0 or later). Use it only if it is already available and the user agrees: before the first check in a conversation, say that it is a local WunderGraph tool and what it will check, and ask. Do not obtain or update it yourself. Run each check with the inputs listed, ask for JSON output, and set the environment variable WG_OFFLINE to 1 on every run so that the tool sends and downloads nothing. Use its built-in command reference only to look up syntax. If it is not available or the user declines, continue with the guidance here and tell the user which checks did not run.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.

## Decision Tree

| Task | Command | Reference (Load Only If Needed) |
| :--- | :--- | :--- |
| Generate GitHub Actions / GitLab pipeline | wg-skills `ci init` (provider `github`, graph `<g>`, namespace `<ns>`, dry-run) | `references/ci-pipeline-patterns.md` |
| Diff base vs. candidate SDL for breaking changes | wg-skills `schema check` (base `<v1.graphql>`, candidate `<v2.graphql>`) | `references/breaking-change-triage.md` |
| Run full subgraph composition + diff check | wg-skills `subgraph check` (dir `./subgraphs`, override `<sg=cand>`, base `<v1>`, candidate `<v2>`) | `references/breaking-change-triage.md` |
| Audit router config for dummy subgraph IDs | wg-skills `router config validate` (file `./config.yaml`) | `references/ci-pipeline-patterns.md` |

## Workflow

1. **Enforce canonical rollout order (`check -> deploy -> publish -> fetch`):**
   - On PRs: run local composition + `schema check` + control-plane wgc `subgraph check` with a **pinned CLI version** (never unpinned `@latest`).
   - On merge: deploy the subgraph code first, then publish the new SDL, then verify router config propagation.
2. **Run local composition & breaking-change check:**
   - Run wg-skills `subgraph check` (dir `./subgraphs`, override `orders=./orders-candidate.graphql`, base `./subgraphs/orders.graphql`, candidate `./orders-candidate.graphql`).
   - Exit `0`: safe to proceed.
   - Exit `3` (`SCHEMA_BREAKING_CHANGES` or `COMPOSITION_FAILED`): inspect `error.diagnostics[]`.
3. **Triage findings before overriding:**
   - **False-positive / warning patterns** (`ENUM_VALUE_ADDED` with client catch-all handling, staged `@override` rollbacks): safe to override once verified.
   - **True breaks** (`FIELD_REMOVED`, `TYPE_REMOVED`, `ENUM_VALUE_REMOVED`, incompatible `FIELD_TYPE_CHANGED`): do **not** blindly override — deprecate with `@deprecated(reason: ...)` or stage shared types with `@inaccessible` first.
4. **Scaffold or repair CI workflow (preview first):**
   - Run wg-skills `ci init` (provider `github`, graph `shop`, namespace `production`, dry-run).
   Apply without `dry-run` once reviewed.
5. **Closed-loop verification gate:** Re-run wg-skills `subgraph check` (dir `./subgraphs`) and confirm exit `0` and zero `ROUTER_DUMMY_SUBGRAPH_IDS` warnings if shipping static router configs.

## High-Impact Pitfalls

- **Dummy subgraph IDs break production traffic checks:** Static execution configs built locally with wgc `router compose` carry placeholder subgraph IDs, silently disconnecting production operation analytics from breaking-change checks. Always fetch production configs from the control plane or map real subgraph IDs.
- **Publish races misdiagnosed as CLI bugs:** When a PR check fails with an incompatible-type error that disappears minutes later, compare check timestamp vs. concurrent subgraph publish timestamps before blaming CLI versions.
- **Unpinned CLI versions in CI:** Always pin exact `wg-skills` and `wgc` versions in CI workflows so control-plane or package updates never break builds unexpectedly.

## References (Load Conditionally, 1 Hop Only)

- Read [references/ci-pipeline-patterns.md](references/ci-pipeline-patterns.md) ONLY when structuring multi-subgraph batch publishing, path filters, or static-config ID hygiene.
- Read [references/breaking-change-triage.md](references/breaking-change-triage.md) ONLY when evaluating scoped overrides, traffic windows, or publish races.
