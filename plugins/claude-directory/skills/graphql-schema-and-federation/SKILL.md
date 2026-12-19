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
compatibility: >-
  Works 100% offline with wg-skills >= 1.0.0 (built on graphql-go-tools/v2).
metadata:
  author: wundergraph
  version: "1.0.0"
  min-cli-version: "1.0.0"
---

# GraphQL Schema Design & Federation v2

Design clean GraphQL schemas, compose federated subgraphs locally, diagnose composition errors, and verify query-plan impact deterministically before pushing.

## Step 0: Preflight & Version Gate

Run once at the start of the task:

- Run wg-skills `version`.

> **Using wg-skills:** The wg-skills checks named in this skill belong to WunderGraph's optional, separately obtained command-line tool (1.0.0 or later). Use it only if it is already available and the user agrees: before the first check in a conversation, say that it is a local WunderGraph tool and what it will check, and ask. Do not obtain or update it yourself. Run each check with the inputs listed, ask for JSON output, and set the environment variable WG_OFFLINE to 1 on every run so that the tool sends and downloads nothing. Use its built-in command reference only to look up syntax. If it is not available or the user declines, continue with the guidance here and tell the user which checks did not run.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.

If this exits non-zero or reports a version below `1.0.0`, continue with the design rules and pitfalls below, and tell the user which checks (lint, composition, plan diff) did not run. Never claim a schema composes or lints cleanly without running the check, and do not guess flags or simulate composition by hand.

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

| Task | Primary Command | Load Reference Only If Needed |
| :--- | :--- | :--- |
| Compose & validate subgraphs | wg-skills `router compose` (dir `<dir>`) | `references/federation-v2-pitfalls.md` when exit `3` reports `FED_*` rules |
| Lint schema design rules (any single SDL file) | wg-skills `schema lint` (file `<sdl>`, relay-pagination) | — |
| Move fields / split monolith / inspect fetches | wg-skills `plan diff` (dir `<dir>`, override `<sg=file>`, operation `<op>`) | `references/query-plan-and-monolith-splits.md` when designing staged `@override` |
| Check impact of deleting a subgraph | wg-skills `subgraph check` (dir `<dir>`, delete `<name>`) | — |

## Workflow

1. **Inspect current ownership before editing:**
   - Run wg-skills `graph owners` (dir `./subgraphs`).
2. **Compose locally to establish baseline (or reproduce errors):**
   - Run wg-skills `router compose` (dir `./subgraphs`).
   - Exit `0`: composition succeeded; check `warnings[]` for silent hazards (`FED_UNUSED_SHAREABLE_VERSION_FLIP`, `FED_ENTITY_NULL_BUBBLE_RISK`).
   - Exit `3` (`COMPOSITION_FAILED`): read `error.diagnostics[]` (`subgraph`, `coordinate`, `rule`, `hint`). Never treat exit `3` as a tool crash.
   - Exit `2` (`UNKNOWN_FLAG` / `MISSING_REQUIRED_FLAG`): run wg-skills `schema router compose`.
3. **Apply minimal, targeted SDL fixes** in the owning subgraph file(s).
4. **Verify query-plan impact** whenever moving fields, changing `@key`/`@requires`, or splitting a monolith:
   - Run wg-skills `plan diff` (dir `./subgraphs`, override `orders=./orders-candidate.graphql`, operation `./query.graphql`).
5. **Closed-loop verification gate (offline pre-check before `wgc`):**
   - Re-run wg-skills `router compose` (dir `./subgraphs`) (offline Federation v2 pre-check) and confirm exit `0` with zero errors.
   - Run wg-skills `schema lint` (file `<modified.graphql>`) and confirm exit `0`.
   - For authoritative production router execution configs, follow up with wgc `router compose` or wgc `subgraph check`.
   - Report the exact subgraphs modified, rules resolved, and any heuristic fetch/hop delta from `plan diff`.

## High-Impact Pitfalls

- **Unused `@shareable` definition silently promotes Fed1 → Fed2:** Declaring `directive @shareable` in a Fed1 subgraph without using it flips the subgraph into Federation v2, breaking all unannotated duplicate fields. Either remove the unused directive definition or explicitly adopt `@link(url: "https://specs.apollo.dev/federation/v2.5", ...)` and annotate shared fields.
- **Shared `input` types intersect across subgraphs:** Optional input fields present in only one subgraph are silently dropped from the supergraph. Keep shared inputs identical across subgraphs or scope input names per subgraph.
- **`@requires` and `@provides` require matching `@external`:** Every field referenced in `@requires(fields: "...")` or `@provides(fields: "...")` must be declared `@external` on the target type in that subgraph.
- **Product-gap escalation:** If a graph depends on unsupported custom directive retention (e.g., `@composeDirective`), do not invent fake router flags — collect a redacted bundle via wg-skills `bundle create` (redact) and escalate clearly.

## References (Load Conditionally, 1 Hop Only)

- Read [references/federation-v2-pitfalls.md](references/federation-v2-pitfalls.md) ONLY when diagnosing `FED_*` composition diagnostics or entity null-bubbling.
- Read [references/query-plan-and-monolith-splits.md](references/query-plan-and-monolith-splits.md) ONLY when planning monolith decomposition, staged `@override`, or fetch-count optimization.
