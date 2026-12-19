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
compatibility: >-
  Works 100% offline with wg-skills >= 1.0.0 (built on graphql-go-tools/v2).
metadata:
  author: wundergraph
  version: "1.0.0"
  min-cli-version: "1.0.0"
---

# GraphQL Client Authoring & Bounded Graph Context

Explore large federated graphs without overflowing context windows, write validated client operations, prevent custom-scalar and enum runtime bugs, and set up typed codegen.

## Step 0: Preflight & Never Dump Full Supergraphs

- Run wg-skills `version`.

> **Using wg-skills:** The wg-skills checks named in this skill belong to WunderGraph's optional, separately obtained command-line tool (1.0.0 or later). Use it only if it is already available and the user agrees: before the first check in a conversation, say that it is a local WunderGraph tool and what it will check, and ask. Do not obtain or update it yourself. Run each check with the inputs listed, ask for JSON output, and set the environment variable WG_OFFLINE to 1 on every run so that the tool sends and downloads nothing. Use its built-in command reference only to look up syntax. If it is not available or the user declines, continue with the guidance here and tell the user which checks did not run.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.

If the CLI is unavailable, still write operations with the rules below, validate them with the project's own codegen or test run, and tell the user that `wg-skills` validation did not run.

**Critical Context Rule:** Never read or dump an entire multi-subgraph supergraph SDL into context. Always search first, then fetch a bounded BFS slice (depth `2`).

## Decision Tree

| Task | Command | Reference (Load Only If Needed) |
| :--- | :--- | :--- |
| Find whether a type/field exists & who owns it | wg-skills `graph search` (dir `<dir>`, query `<term>`, limit `25`) | — |
| Pull compact schema context around 1–3 types | wg-skills `schema fetch` (dir `<dir>`, type `<Type>`, depth `2`) | — |
| Validate client query + variables JSON | wg-skills `query validate` (dir `<dir>`, operation `<op>`, variables `<vars>`) | `references/client-codegen-and-safety.md` |
| Batch-validate all client operations | wg-skills `operations validate` (dir `<dir>`, ops-dir `<dir>`) | — |
| Compute persisted operation SHA-256 hashes | wg-skills `operations hash` (ops-dir `<dir>`) | — |
| Adopt `@defer` or cut waterfall queries | wg-skills `plan` (dir `<dir>`, operation `<op>`) | `references/defer-and-query-efficiency.md` |

For a single, non-federated schema, pass schema `<schema.graphql>` instead of `dir` to `graph search`, `schema fetch`, `query validate`, and `operations validate`.

## Workflow

1. **Search the graph (bounded):**
   - Run wg-skills `graph search` (dir `./subgraphs`, query `order`, limit `25`).
2. **Fetch a bounded type slice (depth `2`):**
   - Run wg-skills `schema fetch` (dir `./subgraphs`, type `Query`, type `Order`, depth `2`).
   Review `data.owners` to see which subgraph owns each type if a needed field is missing (hand off schema additions to `graphql-schema-and-federation` or `cosmo-governance-and-hub`).
3. **Author the operation** with explicit operation names, typed variables, fragments on interfaces/unions (always selecting `__typename`), and minimal fields needed by the UI.
4. **Closed-loop validation gate (before finishing, when wg-skills is in use):**
   - Run wg-skills `query validate` (dir `./subgraphs`, operation `./get-order.graphql`, variables `./vars.json`).
   - Exit `0`: valid operation + variables; returns deterministic `operationHash` and `usesDefer`.
   - Exit `3` (`OPERATION_VALIDATION_FAILED`): fix every diagnostic (missing fields, `SCALAR_VARIABLE_MISMATCH`, `VARIABLES_VALIDATION_FAILED`) and re-run until exit `0`.

## High-Impact Pitfalls

- **`String` variable passed to custom scalar (`DateTime`, `UUID`, `Decimal`):** Strict GraphQL validation rejects a `String` variable when an argument expects `DateTime`. Always declare the exact custom scalar type on the operation variable.
- **Exhaustive client enum switches break on enum additions:** Adding a GraphQL enum value is common; configure client codegen to include a fallback/unknown branch instead of failing deserialization.
- **Disabled router introspection in local dev/staging:** Generate client types against a committed/fetched client SDL file (wg-skills `router compose` (dir `./subgraphs`, out-client-sdl `./client.graphql`)) rather than relying on live introspection endpoints.
- **Union/interface selections missing `__typename`:** Always request `__typename` alongside inline fragments (`... on ConcreteType`) so client caches and type guards narrow safely.

## References (Load Conditionally, 1 Hop Only)

- Read [references/client-codegen-and-safety.md](references/client-codegen-and-safety.md) ONLY when setting up client codegen, handling unknown enum values, or working with disabled introspection / feature-flagged schemas.
- Read [references/defer-and-query-efficiency.md](references/defer-and-query-efficiency.md) ONLY when adopting `@defer`, debugging multipart responses, or consolidating waterfall client queries.
