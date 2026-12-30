---
name: graphql-schema-and-federation
description: >-
  Designs, reviews, and evolves any GraphQL schema (SDL, schema.graphql,
  typeDefs, or code-first) and Federation v2 subgraphs: nullability, naming,
  input/payload mutations, Relay pagination, error unions, deprecation,
  @key/@shareable/@requires/@override, composition errors, and monolith splits.
  Use when the user designs or edits a GraphQL schema or subgraph, even without
  federation. Do not use for client operations (use graphql-client-and-context).
license: Apache-2.0
metadata:
  author: wundergraph
  version: "1.0.0"
---

# GraphQL Schema Design & Federation v2

Design clean GraphQL schemas, compose federated subgraphs locally, diagnose composition errors, and verify query-plan impact before pushing.

## Step 0: Preflight & Version Gate

> **Checks:** The checks named in this skill are steps for Claude, explained under "How to Do the Checks". Prefer a real tool the project already has over a review by eye, and tell the user which checks used a tool and which were a review. Never report a review as a tool result.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.
>
> **Optional tool:** If a check had to be a review and an exact result matters, you may mention once that WunderGraph's optional wg-skills tool can do it, and that the `wg-skills-cli` skill explains it. Use the tool only if the user asks for it.

Never claim that a schema composes cleanly unless a composition tool ran and reported no errors.

## Schema Design Rules (Any GraphQL API, Federated or Not)

- **Nullability is a contract:** make a field non-null only when it can never fail to resolve. A resolver error on a non-null field nulls the nearest nullable parent, so fields backed by another service or subgraph should usually stay nullable. List fields are usually `[Item!]!`.
- **Name by domain, not storage:** types `PascalCase`, fields and arguments `camelCase`, enum values `SCREAMING_SNAKE_CASE`. No `get` prefixes or table names (`orders`, not `getOrdersTable`).
- **One input and one payload per mutation:** `cancelOrder(input: CancelOrderInput!): CancelOrderPayload!`. Name mutations as verb + noun, and return the changed object in the payload so clients can update their cache.
- **Expected failures are data:** model business errors the client must handle (`OutOfStock`, `PaymentDeclined`) as a union or an `errors` field on the payload, and keep the top-level `errors` array for unexpected failures.
- **Paginate every unbounded list:** use Relay connections (`first`/`after`, `edges { cursor node }`, `pageInfo`) for user-facing lists, and cap `first` on the server. Offset pagination is acceptable only for small, stable admin lists.
- **Globally unique `ID`s:** expose `id: ID!` on every entity, treat it as opaque, and add `Query.node(id:)` when clients use Relay or normalized caches.
- **Evolve, never break:** add fields instead of changing types, mark old fields `@deprecated(reason: "Use newField")`, and remove them only after usage reaches zero. Breaking-change detection belongs in `cosmo-schema-ci`.
- **Design for the client's queries:** write the two or three operations the UI needs before adding types, and avoid generic `JSON` scalars or mirroring database tables.

## Decision Tree

| Task | Check | Load Reference Only If Needed |
| :--- | :--- | :--- |
| Compose & validate subgraphs | **composition check** (SDL files in `<dir>`) | `references/federation-v2-pitfalls.md` when composition fails |
| Lint schema design rules (any single SDL file) | **schema review** (for `<sdl>`, including Relay pagination) | — |
| Move fields / split monolith / inspect fetches | **query plan comparison** (SDL files in `<dir>`, with candidate `<sg=file>`, operation `<op>`) | `references/query-plan-and-monolith-splits.md` when designing staged `@override` |
| Check impact of deleting a subgraph | **subgraph change check** (SDL files in `<dir>`, deleting `<name>`) | — |

## Workflow

1. **Inspect current ownership before editing:**
   - Do the **ownership lookup** (SDL files in `./subgraphs`).
2. **Compose locally to establish baseline (or reproduce errors):**
   - Do the **composition check** (SDL files in `./subgraphs`).
   - If it passes, still look for two silent hazards: an unused `@shareable` definition that turns on Federation v2, and entities whose missing items bubble nulls up.
   - If it fails, note the subgraph, type, field, and rule of each error before editing.
3. **Apply minimal, targeted SDL fixes** in the owning subgraph file(s).
4. **Verify query-plan impact** whenever moving fields, changing `@key`/`@requires`, or splitting a monolith:
   - Do the **query plan comparison** (SDL files in `./subgraphs`, with candidate `orders=./orders-candidate.graphql`, operation `./query.graphql`).
5. **Closed-loop verification gate (before publishing):**
   - Re-do the **composition check** (SDL files in `./subgraphs`) and confirm that there are no errors.
   - Do the **schema review** (for `<modified.graphql>`) and confirm that it passes.
   - For the authoritative production result, follow up with wgc `subgraph check`.
   - Report the exact subgraphs modified, rules resolved, and any estimated change in fetches or entity hops.

## How to Do the Checks

- **Composition check:** Compose all subgraph SDL files. If wgc is available, list them in a graph file and use wgc `router compose`, which works locally; otherwise use the project's own composition command. If there is neither, review the SDL files together: a non-key field defined in two subgraphs needs `@shareable` or `@override`, every field named in `@requires` or `@provides` needs `@external`, same-named types and inputs must agree, and every entity must be reachable through a `@key`. For a candidate file, use it in place of the subgraph's current one. For an excluded tag, confirm that no element with that tag is left in the client schema. The client schema is the composed schema without federation directives and `@inaccessible` elements.
- **Schema review:** Review the SDL for naming, nullability, input and payload types, unbounded lists, deprecation reasons, and Relay pagination. Use the project's GraphQL linter too if it has one.
- **Subgraph change check:** Do the composition check with the candidate in place, or without the subgraph when it is to be deleted, and then the breaking-change check on the changed SDL. For a deletion, also list every `@external` field and entity that depends on that subgraph.
- **Query plan comparison:** Do the query plan review for each operation before and after the change, and compare the fetches and entity hops.
- **Response comparison:** Compare the two JSON files by path, ignoring object key order but not list order. List every missing, extra, or changed value, including `errors`.
- **Ownership lookup:** Search the subgraph SDL files for each type and field, and list the subgraphs that define it, noting `@external`, `@shareable`, and `@override`.
- **Breaking-change check:** Compare the base and candidate SDL with the project's schema diff tool, or type by type. Removed fields, types, or enum values, changed field types, and new required arguments or input fields are breaking. New enum values and new union members are dangerous.
- **Query plan review:** Trace the operation field by field: note which subgraph owns each field, and count the fetches and the entity hops that must wait for an earlier fetch. If a router is running, use its query plan instead of the estimate.

## High-Impact Pitfalls

- **Unused `@shareable` definition silently promotes Fed1 → Fed2:** Declaring `directive @shareable` in a Fed1 subgraph without using it flips the subgraph into Federation v2, breaking all unannotated duplicate fields. Either remove the unused directive definition or explicitly adopt `@link(url: "https://specs.apollo.dev/federation/v2.5", ...)` and annotate shared fields.
- **Shared `input` types intersect across subgraphs:** Optional input fields present in only one subgraph are silently dropped from the supergraph. Keep shared inputs identical across subgraphs or scope input names per subgraph.
- **`@requires` and `@provides` require matching `@external`:** Every field referenced in `@requires(fields: "...")` or `@provides(fields: "...")` must be declared `@external` on the target type in that subgraph.
- **Product-gap escalation:** If a graph depends on unsupported custom directive retention (e.g., `@composeDirective`), do not invent fake router flags — make a redacted support bundle and escalate clearly.

## References (Load Conditionally, 1 Hop Only)

- Read [references/federation-v2-pitfalls.md](references/federation-v2-pitfalls.md) ONLY when diagnosing composition errors or entity null-bubbling.
- Read [references/query-plan-and-monolith-splits.md](references/query-plan-and-monolith-splits.md) ONLY when planning monolith decomposition, staged `@override`, or fetch-count optimization.
