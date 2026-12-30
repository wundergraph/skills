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
metadata:
  author: wundergraph
  version: "1.0.0"
---

# Cosmo Schema CI/CD Pipelines & Breaking-Change Triage

Automate PR schema checks, enforce safe `check -> deploy -> publish` ordering, distinguish real client breaks from safe false positives, and protect production analytics linkage.

## Step 0: Before You Start

> **Checks:** The checks named in this skill are steps for Claude, explained under "How to Do the Checks". Prefer a real tool the project already has over a review by eye, and tell the user which checks used a tool and which were a review. Never report a review as a tool result.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.
>
> **Optional tool:** If a check had to be a review and an exact result matters, you may mention once that WunderGraph's optional wg-skills tool can do it, and that the `wg-skills-cli` skill explains it. Use the tool only if the user asks for it.

## Decision Tree

| Task | Check | Reference (Load Only If Needed) |
| :--- | :--- | :--- |
| Generate GitHub Actions / GitLab pipeline | **CI workflow draft** (provider `github`, graph `<g>`, namespace `<ns>`, draft only) | `references/ci-pipeline-patterns.md` |
| Diff base vs. candidate SDL for breaking changes | **breaking-change check** (base `<v1.graphql>`, candidate `<v2.graphql>`) | `references/breaking-change-triage.md` |
| Run full subgraph composition + diff check | **subgraph change check** (SDL files in `./subgraphs`, with candidate `<sg=cand>`, base `<v1>`, candidate `<v2>`) | `references/breaking-change-triage.md` |
| Audit router config for dummy subgraph IDs | **router config check** (for `./config.yaml`) | `references/ci-pipeline-patterns.md` |

## Workflow

1. **Enforce canonical rollout order (`check -> deploy -> publish -> fetch`):**
   - On PRs: run local composition + **breaking-change check** + control-plane wgc `subgraph check` with a **pinned CLI version** (never unpinned `@latest`).
   - On merge: deploy the subgraph code first, then publish the new SDL, then verify router config propagation.
2. **Run local composition & breaking-change check:**
   - Do the **subgraph change check** (SDL files in `./subgraphs`, with candidate `orders=./orders-candidate.graphql`, base `./subgraphs/orders.graphql`, candidate `./orders-candidate.graphql`).
   - If nothing is reported, it is safe to proceed. Otherwise triage each finding as below.
3. **Triage findings before overriding:**
   - **False-positive / warning patterns** (`ENUM_VALUE_ADDED` with client catch-all handling, staged `@override` rollbacks): safe to override once verified.
   - **True breaks** (`FIELD_REMOVED`, `TYPE_REMOVED`, `ENUM_VALUE_REMOVED`, incompatible `FIELD_TYPE_CHANGED`): do **not** blindly override — deprecate with `@deprecated(reason: ...)` or stage shared types with `@inaccessible` first.
4. **Scaffold or repair CI workflow (preview first):**
   - Do the **CI workflow draft** (provider `github`, graph `shop`, namespace `production`, draft only).
   Apply without `dry-run` once reviewed.
5. **Closed-loop verification gate:** Re-do the **subgraph change check** (SDL files in `./subgraphs`) and confirm that it passes, with no placeholder subgraph IDs if shipping static router configs.

## How to Do the Checks

- **Composition check:** Compose all subgraph SDL files. If wgc is available, list them in a graph file and use wgc `router compose`, which works locally; otherwise use the project's own composition command. If there is neither, review the SDL files together: a non-key field defined in two subgraphs needs `@shareable` or `@override`, every field named in `@requires` or `@provides` needs `@external`, same-named types and inputs must agree, and every entity must be reachable through a `@key`. For a candidate file, use it in place of the subgraph's current one. For an excluded tag, confirm that no element with that tag is left in the client schema. The client schema is the composed schema without federation directives and `@inaccessible` elements.
- **Router config check:** Compare every key in the file with the Cosmo Router configuration schema for the router version in use, including its spelling and nesting. Flag unknown or deprecated keys, literal secrets, wildcard or client-supplied identity headers, missing authentication, timeouts under one second, and placeholder subgraph IDs in static execution configs. Starting the router locally with the file confirms the result.
- **Breaking-change check:** Compare the base and candidate SDL with the project's schema diff tool, or type by type. Removed fields, types, or enum values, changed field types, and new required arguments or input fields are breaking. New enum values and new union members are dangerous.
- **Subgraph change check:** Do the composition check with the candidate in place, or without the subgraph when it is to be deleted, and then the breaking-change check on the changed SDL. For a deletion, also list every `@external` field and entity that depends on that subgraph.
- **CI workflow draft:** Write a workflow for the provider with path filters, a pinned wgc version, a check on pull requests, and a publish step after deployment. Read credentials from the provider's secret store. Show the draft before saving it.

## High-Impact Pitfalls

- **Dummy subgraph IDs break production traffic checks:** Static execution configs built locally with wgc `router compose` carry placeholder subgraph IDs, silently disconnecting production operation analytics from breaking-change checks. Always fetch production configs from the control plane or map real subgraph IDs.
- **Publish races misdiagnosed as CLI bugs:** When a PR check fails with an incompatible-type error that disappears minutes later, compare check timestamp vs. concurrent subgraph publish timestamps before blaming CLI versions.
- **Unpinned CLI versions in CI:** Always pin the exact `wgc` version in CI workflows so control-plane or package updates never break builds unexpectedly.

## References (Load Conditionally, 1 Hop Only)

- Read [references/ci-pipeline-patterns.md](references/ci-pipeline-patterns.md) ONLY when structuring multi-subgraph batch publishing, path filters, or static-config ID hygiene.
- Read [references/breaking-change-triage.md](references/breaking-change-triage.md) ONLY when evaluating scoped overrides, traffic windows, or publish races.
