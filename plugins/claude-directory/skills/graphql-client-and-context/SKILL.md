---
name: graphql-client-and-context
description: >-
  Writes and validates GraphQL client operations (queries, mutations, fragments,
  variables, @defer) and typed codegen for Apollo Client, urql, Relay,
  graphql-request, and GraphQL Code Generator; explores large schemas without
  dumping SDL; fixes overfetching and waterfalls. Use when the user writes a
  gql/graphql operation, sets up GraphQL codegen, or explores any GraphQL
  schema. Do not use for schema changes (use graphql-schema-and-federation).
license: Apache-2.0
metadata:
  author: wundergraph
  version: "1.0.0"
---

# GraphQL Client Authoring & Bounded Graph Context

Explore large federated graphs without overflowing context windows, write validated client operations, prevent custom-scalar and enum runtime bugs, and set up typed codegen.

## Step 0: Preflight & Never Dump Full Supergraphs

> **Checks:** The checks named in this skill are steps for Claude, explained under "How to Do the Checks". Prefer a real tool the project already has over a review by eye, and tell the user which checks used a tool and which were a review. Never report a review as a tool result.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.
>
> **Optional tool:** If a check had to be a review and an exact result matters, you may mention once that WunderGraph's optional wg-skills tool can do it, and that the `wg-skills-cli` skill explains it. Use the tool only if the user asks for it.

**Critical Context Rule:** Never read or dump an entire multi-subgraph supergraph SDL into context. Always search first, then fetch a bounded BFS slice (depth `2`).

## Decision Tree

| Task | Check | Reference (Load Only If Needed) |
| :--- | :--- | :--- |
| Find whether a type/field exists & who owns it | **schema search** (SDL files in `<dir>`, query `<term>`, limit `25`) | — |
| Pull compact schema context around 1–3 types | **bounded schema read** (SDL files in `<dir>`, type `<Type>`, depth `2`) | — |
| Validate client query + variables JSON | **operation check** (SDL files in `<dir>`, operation `<op>`, variables `<vars>`) | `references/client-codegen-and-safety.md` |
| Batch-validate all client operations | **operation set check** (SDL files in `<dir>`, operations in `<dir>`) | — |
| Compute persisted operation SHA-256 hashes | **operation hashes** (operations in `<dir>`) | — |
| Adopt `@defer` or cut waterfall queries | **query plan review** (SDL files in `<dir>`, operation `<op>`) | `references/defer-and-query-efficiency.md` |

For a single, non-federated schema, do the same checks on that one schema file.

## Workflow

1. **Search the graph (bounded):**
   - Do the **schema search** (SDL files in `./subgraphs`, query `order`, limit `25`).
2. **Fetch a bounded type slice (depth `2`):**
   - Do the **bounded schema read** (SDL files in `./subgraphs`, type `Query`, type `Order`, depth `2`).
   Note which subgraph owns each type if a needed field is missing (hand off schema additions to `graphql-schema-and-federation` or `cosmo-governance-and-hub`).
3. **Author the operation** with explicit operation names, typed variables, fragments on interfaces/unions (always selecting `__typename`), and minimal fields needed by the UI.
4. **Closed-loop validation gate (before finishing):**
   - Do the **operation check** (SDL files in `./subgraphs`, operation `./get-order.graphql`, variables `./vars.json`).
   - Fix every missing field, scalar mismatch, and invalid variable, and repeat until it passes.

## How to Do the Checks

- **Composition check:** Compose all subgraph SDL files. If wgc is available, list them in a graph file and use wgc `router compose`, which works locally; otherwise use the project's own composition command. If there is neither, review the SDL files together: a non-key field defined in two subgraphs needs `@shareable` or `@override`, every field named in `@requires` or `@provides` needs `@external`, same-named types and inputs must agree, and every entity must be reachable through a `@key`. For a candidate file, use it in place of the subgraph's current one. For an excluded tag, confirm that no element with that tag is left in the client schema. The client schema is the composed schema without federation directives and `@inaccessible` elements.
- **Operation check:** Validate the operation against the client schema with the project's GraphQL library, code generator, or linter. Check that every field and argument exists, variable types match exactly (including custom scalars), required variables are present, and fragments fit their types. Report missing fields by type and name, and whether the operation uses `@defer`.
- **Operation set check:** Do the operation check for every file in the folder, with the project's GraphQL code generator or linter where it has one, and list the failures by file.
- **Operation hashes:** Compute the SHA-256 hash of each operation's exact text, as the client sends it, with the project's persisted-operation tooling or a standard hash function.
- **Query plan review:** Trace the operation field by field: note which subgraph owns each field, and count the fetches and the entity hops that must wait for an earlier fetch. If a router is running, use its query plan instead of the estimate.
- **Schema search:** Search the SDL files for the term, show only matching types and fields with their file names, and stop at the limit.
- **Bounded schema read:** Read only the definitions of the named types and the types they refer to, up to the given depth. Do not read whole files.

## High-Impact Pitfalls

- **`String` variable passed to custom scalar (`DateTime`, `UUID`, `Decimal`):** Strict GraphQL validation rejects a `String` variable when an argument expects `DateTime`. Always declare the exact custom scalar type on the operation variable.
- **Exhaustive client enum switches break on enum additions:** Adding a GraphQL enum value is common; configure client codegen to include a fallback/unknown branch instead of failing deserialization.
- **Disabled router introspection in local dev/staging:** Generate client types against a committed/fetched client SDL file (**composition check** (SDL files in `./subgraphs`, save the client schema as `./client.graphql`)) rather than relying on live introspection endpoints.
- **Union/interface selections missing `__typename`:** Always request `__typename` alongside inline fragments (`... on ConcreteType`) so client caches and type guards narrow safely.

## References (Load Conditionally, 1 Hop Only)

- Read [references/client-codegen-and-safety.md](references/client-codegen-and-safety.md) ONLY when setting up client codegen, handling unknown enum values, or working with disabled introspection / feature-flagged schemas.
- Read [references/defer-and-query-efficiency.md](references/defer-and-query-efficiency.md) ONLY when adopting `@defer`, debugging multipart responses, or consolidating waterfall client queries.
