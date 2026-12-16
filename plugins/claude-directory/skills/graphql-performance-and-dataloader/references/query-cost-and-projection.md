# Query Cost, Projection, and Bounded Lists

## Projection (Load Only What Is Selected)

- Read the selection set to choose columns or joins: `graphql-parse-resolve-info` or the resolver `info` (JS), `graphql.CollectFieldsCtx` (gqlgen), `info.selected_fields` (Strawberry), `DataFetchingFieldSelectionSet` (graphql-java), `[UseProjection]` (Hot Chocolate with EF Core).
- ORM-aware schema builders (Pothos Prisma plugin, Hot Chocolate projections, PostGraphile) do this automatically; prefer them to hand-written projection when available.
- Projection and DataLoader combine: the loader batches by key, and the batch function selects only the needed columns.

## Bounded Lists

- Every list field that can grow takes `first`/`last` (or `limit`) with a server-side default and maximum (for example default 20, maximum 100). Reject or clamp larger values.
- Return `totalCount` only when it is cheap; `COUNT(*)` on large tables can cost more than the page itself.

## Cost and Depth Limits

- Limit depth, aliases, and root fields per operation, and estimate cost as the product of list sizes along each path (`first: 100` under `first: 100` is 10,000 nodes).
- In Node servers, use an Envelop plugin or `graphql-depth-limit`/cost-analysis validation rules; in Hot Chocolate, the built-in cost analysis; in gqlgen, `extension.FixedComplexityLimit`.
- In WunderGraph Cosmo, enforce limits at the router instead (`cosmo-router-security`).

## Persisted Operations

Persisted (allowlisted) operations remove parse and validation cost per request and block arbitrary expensive queries. Router-level setup is in `cosmo-router-security`.
