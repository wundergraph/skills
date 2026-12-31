---
name: cosmo-feature-flags
description: >-
  Plan, validate, and operate progressive subgraph delivery with WunderGraph
  Cosmo feature flags: publish feature subgraphs in valid order, route canary
  traffic via headers or cookies, verify variant composition and query plans,
  compare responses, roll back instantly, and prune stale flags. Use when
  shipping risky subgraph changes behind a feature flag. Do not use for routine
  CI publish pipelines (use cosmo-schema-ci) or Apollo migration cutovers (use
  cosmo-migrate-from-apollo).
license: Apache-2.0
metadata:
  author: wundergraph
  version: "1.0.0"
---

# Cosmo Feature Flags & Progressive Traffic Shifting

Ship risky subgraph changes safely behind feature flags with verified composition, controlled canary routing, response comparison, and disciplined flag cleanup.

## Step 0: Preflight & Plan-Limit Check

> **Checks:** The checks named in this skill are steps for Claude, explained under "How to Do the Checks". Prefer a real tool the project already has over a review by eye, and tell the user which checks used a tool and which were a review. Never report a review as a tool result.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.
>
> **Optional tool:** If a check had to be a review and an exact result matters, you may mention once that WunderGraph's optional wg-skills tool can do it, and that the `wg-skills-cli` skill explains it. Use the tool only if the user asks for it.

Before creating new feature flags in production, check current active flag counts against organization limits and prune stale flags first.

## Workflow

1. **Validate feature-flag composition and rollout order:**
   - Do the **feature-flag check** (SDL files in `./subgraphs`, with candidate `orders=./orders-beta.graphql`, flag `orders-v2`).
   - Pass base-published `false` if the base subgraph has never been published yet — the base subgraph **must** be published at least once before attaching a feature subgraph.
   - If it fails: fix composition errors in the feature subgraph before creating the flag.
2. **Verify query-plan impact on the flagged variant:**
   - Do the **query plan comparison** (SDL files in `./subgraphs`, with candidate `orders=./orders-beta.graphql`, operations in `./operations`).
3. **Execute staged canary rollout:**
   - Publish the feature subgraph and attach it to the flag (`orders-v2`).
   - Route canary traffic via header (`X-Feature-Flag: orders-v2`), cookie, or load-balancer percentage split.
   - Compare responses against baseline (**response comparison** (left `./base-resp.json`, right `./flag-resp.json`)) and monitor error rates / latency.
4. **Promote or roll back instantly:**
   - On regression: disable the feature flag immediately (zero redeployment required).
   - On success: promote the schema to the base subgraph, then prune the retired feature flag so composition stays fast and within flag limits.

## How to Do the Checks

- **Composition check:** Compose all subgraph SDL files. If wgc is available, list them in a graph file and use wgc `router compose`, which works locally; otherwise use the project's own composition command. If there is neither, review the SDL files together: a non-key field defined in two subgraphs needs `@shareable` or `@override`, every field named in `@requires` or `@provides` needs `@external`, same-named types and inputs must agree, and every entity must be reachable through a `@key`. For a candidate file, use it in place of the subgraph's current one. For an excluded tag, confirm that no element with that tag is left in the client schema. The client schema is the composed schema without federation directives and `@inaccessible` elements.
- **Query plan comparison:** Do the query plan review for each operation before and after the change, and compare the fetches and entity hops.
- **Feature-flag check:** Do the composition check for the base graph and again with the feature subgraph in place of its base. Confirm the order: base subgraph published, feature subgraph published, flag created.
- **Response comparison:** Compare the two JSON files by path, ignoring object key order but not list order. List every missing, extra, or changed value, including `errors`.
- **Query plan review:** Trace the operation field by field: note which subgraph owns each field, and count the fetches and the entity hops that must wait for an earlier fetch. If a router is running, use its query plan instead of the estimate.

## High-Impact Pitfalls

- **Creating a feature flag before the initial base publish:** Cosmo requires at least one published base subgraph schema before a feature subgraph can attach cleanly.
- **Accumulating stale feature flags:** Unpruned flags bloat composition time and hit organization flag caps. Always include a cleanup step once a canary promotes.
- **Skipping query-plan diffing on flagged variants:** A schema change that composes cleanly can still double the entity hops; do the query plan comparison before enabling canary traffic.

## References (Load Conditionally, 1 Hop Only)

- Read [references/canary-and-cleanup.md](references/canary-and-cleanup.md) ONLY when setting up multi-header routing, response header observability, or bulk stale-flag cleanup.
