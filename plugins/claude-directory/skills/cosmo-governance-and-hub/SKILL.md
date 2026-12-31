---
name: cosmo-governance-and-hub
description: >-
  Manage GraphQL schema governance with Cosmo and WunderGraph Hub: author
  consumer-driven dream queries and proposals, sync Hub with Git, enforce lint
  rules (Relay pagination, deprecation reasons), build @tag schema contracts,
  and safely prune deprecated fields. Use when governing shared graphs or
  defining contracts. Do not use for CI publish pipelines (use cosmo-schema-ci)
  or Federation composition bugs (use graphql-schema-and-federation).
license: Apache-2.0
metadata:
  author: wundergraph
  version: "1.0.0"
---

# Cosmo Governance, Schema Contracts & WunderGraph Hub

Enforce consistent API standards across teams with automated linting, tag-based audience contracts, consumer-driven proposals, Hub Git sync, and safe deprecation pruning.

## Step 0: Preflight & Entitlement Awareness

> **Checks:** The checks named in this skill are steps for Claude, explained under "How to Do the Checks". Prefer a real tool the project already has over a review by eye, and tell the user which checks used a tool and which were a review. Never report a review as a tool result.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.
>
> **Optional tool:** If a check had to be a review and an exact result matters, you may mention once that WunderGraph's optional wg-skills tool can do it, and that the `wg-skills-cli` skill explains it. Use the tool only if the user asks for it.

Before recommending plan-gated controls (such as custom check-extension webhooks or extended traffic retention windows), confirm the organization's plan tier instead of assuming enterprise features are active.

## Decision Tree

| Task | Check | Reference (Load Only If Needed) |
| :--- | :--- | :--- |
| Validate a consumer "dream query" & locate missing fields | **operation check** (SDL files in `./subgraphs`, operation `./dream.graphql`) | `references/proposals-and-hub-sync.md` |
| Enforce house schema lint rules (Relay pagination, naming, deprecations) | **schema review** (for `<sdl>`, including Relay pagination) | `references/proposals-and-hub-sync.md` |
| Compose & verify a tag-based audience contract | **composition check** (SDL files in `./subgraphs`, excluding tag `internal`, save the client schema as `./public.graphql`) | `references/contracts-and-pruning.md` |
| Check safe deletion of a subgraph | **subgraph change check** (SDL files in `./subgraphs`, deleting `<subgraph>`) | `references/contracts-and-pruning.md` |
| Verify deprecation / removal PR safety | **breaking-change check** (base `<v1>`, candidate `<v2>`) | `references/contracts-and-pruning.md` |

## Workflow

1. **Consumer-driven schema proposal loop:**
   - Validate the consumer's dream query (**operation check** (SDL files in `./subgraphs`, operation `./dream.graphql`)) to identify exact missing fields.
   - Look up the owning subgraph (**ownership lookup** (SDL files in `./subgraphs`, coordinate `<Type>`)).
   - Draft the minimal SDL addition in the owning subgraph and verify both the **schema review** and the **composition check** pass.
2. **Audience contracts (`@tag` filtering):**
   - Tag internal or partner-scoped fields with `@tag(name: "internal")` / `@tag(name: "partner")`.
   - Run an offline contract pre-check:
     - Do the **composition check** (SDL files in `./subgraphs`, excluding tag `internal`).
   - Read the client schema to verify that tagged types and fields are excluded before creating the production contract via wgc `contract create`.
3. **Deprecation & graph pruning lifecycle:**
   - First PR: annotate target fields with `@deprecated(reason: "Use <newField>; scheduled removal YYYY-MM")` and confirm the **schema review** passes.
   - Removal PR: confirm zero usage across the full retention window, do the **subgraph change check** (SDL files in `./subgraphs`, deleting `<sg>`) (or the **breaking-change check**), and open the cleanup PR only after traffic verification.
4. **Closed-loop verification gate:** Confirm the **schema review** and the **composition check** both pass with zero unexpected excluded-field leaks.

## How to Do the Checks

- **Composition check:** Compose all subgraph SDL files. If wgc is available, list them in a graph file and use wgc `router compose`, which works locally; otherwise use the project's own composition command. If there is neither, review the SDL files together: a non-key field defined in two subgraphs needs `@shareable` or `@override`, every field named in `@requires` or `@provides` needs `@external`, same-named types and inputs must agree, and every entity must be reachable through a `@key`. For a candidate file, use it in place of the subgraph's current one. For an excluded tag, confirm that no element with that tag is left in the client schema. The client schema is the composed schema without federation directives and `@inaccessible` elements.
- **Operation check:** Validate the operation against the client schema with the project's GraphQL library, code generator, or linter. Check that every field and argument exists, variable types match exactly (including custom scalars), required variables are present, and fragments fit their types. Report missing fields by type and name, and whether the operation uses `@defer`.
- **Schema review:** Review the SDL for naming, nullability, input and payload types, unbounded lists, deprecation reasons, and Relay pagination. Use the project's GraphQL linter too if it has one.
- **Breaking-change check:** Compare the base and candidate SDL with the project's schema diff tool, or type by type. Removed fields, types, or enum values, changed field types, and new required arguments or input fields are breaking. New enum values and new union members are dangerous.
- **Subgraph change check:** Do the composition check with the candidate in place, or without the subgraph when it is to be deleted, and then the breaking-change check on the changed SDL. For a deletion, also list every `@external` field and entity that depends on that subgraph.
- **Ownership lookup:** Search the subgraph SDL files for each type and field, and list the subgraphs that define it, noting `@external`, `@shareable`, and `@override`.

## High-Impact Pitfalls

- **Deleting a subgraph without checking cross-subgraph `@external` dependencies:** Always simulate removal with the **subgraph change check** (SDL files in `./subgraphs`, deleting `<name>`) first; removing the sole owner of an `@external` field breaks composition (external without owner).
- **Missing `@deprecated(reason: ...)`:** Always include a migration replacement and timeline so consumers and automated pruning tools know when removal is safe.
- **Unbounded list fields on root `Query`:** Enforce Relay cursor pagination (`first`/`after` + `Connection`/`Edge`/`PageInfo`) with `relay-pagination`.

## References (Load Conditionally, 1 Hop Only)

- Read [references/proposals-and-hub-sync.md](references/proposals-and-hub-sync.md) ONLY when structuring Hub Git sync, proposal-to-PR workflows, or check extensions.
- Read [references/contracts-and-pruning.md](references/contracts-and-pruning.md) ONLY when designing multi-audience tag contracts or automated unused-field removal PRs.
