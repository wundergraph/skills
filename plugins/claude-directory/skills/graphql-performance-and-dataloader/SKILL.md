---
name: graphql-performance-and-dataloader
description: >-
  Diagnoses slow GraphQL queries, resolver N+1 problems, and excessive database
  calls; adds request-scoped DataLoader batching, batches __resolveReference
  entity lookups, and writes query-count regression tests. Use when a GraphQL
  query is slow, resolvers repeat database calls, or the user mentions N+1 or
  DataLoader. Do not use for router plan caching (use cosmo-router-ops).
license: Apache-2.0
metadata:
  author: wundergraph
  version: "1.0.0"
---

# GraphQL Performance: N+1, DataLoader, and Query Cost

Measure first, batch the resolvers that fan out, and lock the fix in with a test that counts queries.

## Step 0: Measure Before Changing Code

1. Reproduce with one concrete operation and variables. Fix one slow operation at a time.
2. Count backend calls for that operation: enable SQL logging (Prisma `log: ['query']`, Sequelize `logging`, GORM `Debug()`, SQLAlchemy `echo=True`, EF Core `LogTo`, Hibernate `show_sql`) or read the trace spans. Record the number of statements and the wall time.
3. The N+1 signature: one query for the list, then one query per item with the same shape and a different ID. With nested lists it multiplies (1 + N + N×M).

In a federated graph, also check how many subgraph fetches and entity hops the operation needs (optional):

- Do the **query plan review** (SDL files in `./subgraphs`, operation `./slow-query.graphql`).

> **Checks:** The checks named in this skill are steps for Claude, explained under "How to Do the Checks". Prefer a real tool the project already has over a review by eye, and tell the user which checks used a tool and which were a review. Never report a review as a tool result.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.
>
> **Optional tool:** If a check had to be a review and an exact result matters, you may mention once that WunderGraph's optional wg-skills tool can do it, and that the `wg-skills-cli` skill explains it. Use the tool only if the user asks for it.

## Decision Tree

| Symptom | Fix | Load Reference Only If Needed |
| :--- | :--- | :--- |
| One query per list item in a field resolver | Request-scoped DataLoader keyed by the foreign key | `references/dataloader-by-language.md` |
| Many `_entities` representations each hit the database | Batch `__resolveReference` through a DataLoader | `references/dataloader-by-language.md` |
| Resolver loads whole rows or joins that the query never selects | Read the selection set and project or join only what is requested | `references/query-cost-and-projection.md` |
| Same subgraph called repeatedly across entity hops | Move or `@provides` fields to cut hops | Use `graphql-schema-and-federation` (**query plan comparison**) |
| A client can request unbounded lists or deep nesting | Cap page sizes in resolvers; cost limits at the edge | `references/query-cost-and-projection.md` |
| Router-level caching or plan cache tuning | Hand off | Use `cosmo-router-ops` |

## DataLoader Rules

- **One loader instance per request**, created in the context factory. A shared loader caches data across users and serves stale or unauthorized results.
- **The batch function must return one result per key, in key order.** Map rows by key and return `null` (or an `Error`) for missing keys; returning rows in database order silently attaches data to the wrong parent.
- **Batch on the foreign key, not the parent:** `ordersByCustomerId.load(customer.id)` returns a list per key; `customerById.load(order.customerId)` returns one object per key.
- **Arguments change the key:** a field with arguments (`orders(status: OPEN)`) needs a loader per argument combination, or a composite key with a `cacheKeyFn`.
- **Authorize inside or after the loader** with the request's principal, and never cache across principals.
- **Let batching happen:** load all keys before awaiting (`Promise.all`, `loadMany`, goroutines with a wait window). Sequential awaits in a loop send one batch per item.

## Workflow

1. Measure the baseline (statement count and time) for the operation.
2. Add or fix the loader in the context factory and route the field resolver or `__resolveReference` through it.
3. Measure again. A list of N items with one child relation should drop from N+1 statements to 2, independent of N.
4. Add a regression test that executes the operation in-process with a statement counter and asserts the exact count for two different list sizes (for example 3 and 30 items both give 2 statements). See `graphql-testing` for in-process execution.
5. Report before and after numbers, the loaders added, and any fields left unbatched.

## How to Do the Checks

- **Query plan review:** Trace the operation field by field: note which subgraph owns each field, and count the fetches and the entity hops that must wait for an earlier fetch. If a router is running, use its query plan instead of the estimate.
- **Query plan comparison:** Do the query plan review for each operation before and after the change, and compare the fetches and entity hops.

## High-Impact Pitfalls

- **Loader cache as an application cache:** DataLoader caching is per request. Cross-request caching needs explicit TTLs and invalidation (response cache, entity cache, or CDN), not a global loader.
- **`IN` lists with thousands of keys:** set `maxBatchSize` (or chunk in the batch function) to stay under database parameter limits.
- **Batching hides missing indexes:** after batching, the `WHERE fk IN (...)` query must use an index on the foreign key.
- **Over-fetching in the batch function:** select only the columns the schema exposes for that type.

## References (Load Conditionally, 1 Hop Only)

- Read [references/dataloader-by-language.md](references/dataloader-by-language.md) ONLY when adding a loader in a specific language or framework, or batching `__resolveReference`.
- Read [references/query-cost-and-projection.md](references/query-cost-and-projection.md) ONLY when projecting selected fields, capping page sizes, or adding cost and depth limits.
