---
name: graphql-server-resolvers
description: >-
  Implements and reviews GraphQL server resolvers in Apollo Server, GraphQL
  Yoga, Pothos, NestJS, gqlgen, Strawberry, graphql-java/DGS, and Hot
  Chocolate: schema-first vs code-first, resolver context and auth, interfaces
  and unions, error masking, file uploads, and subscriptions over graphql-ws or
  SSE. Use when writing or debugging GraphQL server code or resolvers. Do not
  use for SDL-only design (use graphql-schema-and-federation).
license: Apache-2.0
compatibility: >-
  Framework-agnostic guidance; optional offline checks with wg-skills >= 1.0.0.
metadata:
  author: wundergraph
  version: "1.0.0"
  min-cli-version: "1.0.0"
---

# GraphQL Server & Resolver Implementation

Write resolvers that are thin, typed, authorized per object, and safe to expose, in whatever GraphQL server framework the project already uses.

## Step 0: Identify the Stack Before Writing Code

1. Find the server framework and its major version in the project's dependency manifest. Never switch frameworks unless the user asks.
2. Decide whether the project is **schema-first** (SDL files plus resolver maps or generated stubs) or **code-first** (types declared in code: Pothos, NestJS code-first, Strawberry, Hot Chocolate). gqlgen and DGS are schema-first. Follow the existing style.
3. Find the resolver type generator if there is one (GraphQL Code Generator `typescript-resolvers`, gqlgen, DGS codegen) and regenerate after every SDL change instead of hand-writing resolver types.

Optional offline checks (skip if the CLI is not available, and say so):

- Run wg-skills `version`.

> **Using wg-skills:** The wg-skills checks named in this skill belong to WunderGraph's optional, separately obtained command-line tool (1.0.0 or later). Use it only if it is already available and the user agrees: before the first check in a conversation, say that it is a local WunderGraph tool and what it will check, and ask. Do not obtain or update it yourself. Run each check with the inputs listed, ask for JSON output, and set the environment variable WG_OFFLINE to 1 on every run so that the tool sends and downloads nothing. Use its built-in command reference only to look up syntax. If it is not available or the user declines, continue with the guidance here and tell the user which checks did not run.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.

## Decision Tree

| Task | Do This | Load Reference Only If Needed |
| :--- | :--- | :--- |
| Resolver code in Node.js (Apollo Server, Yoga, Pothos, NestJS) | Follow the rules below | `references/node-frameworks.md` |
| Resolver code in Go, Python, JVM, or .NET | Follow the rules below | `references/go-python-jvm-dotnet.md` |
| Subscriptions, file uploads, or error masking | Follow the rules below | `references/subscriptions-uploads-errors.md` |
| A list field triggers one query per item (N+1) | Hand off | Use `graphql-performance-and-dataloader` |
| Tests for resolvers or operations | Hand off | Use `graphql-testing` |
| Depth/complexity limits, introspection, CSRF | Hand off | Router-level: `cosmo-router-security` |

## Resolver Rules

- **Thin resolvers:** a resolver maps arguments to a call into the service or data layer and maps the result back. Business rules, SQL, and HTTP calls live in services that tests can call without GraphQL.
- **Per-request context:** build the context once per request with the authenticated principal, request-scoped DataLoaders, and service clients. Never store user data or loaders in module-level singletons; they leak across requests.
- **Authorize objects, not just entry points:** check access where the object is loaded (service or loader), so `order(id:)`, `customer.orders`, and `node(id:)` all enforce the same rule. A check only on `Query.order` leaves the nested paths open.
- **Field resolvers for computed or remote data only:** let default resolvers return plain properties. Add a field resolver when a field is computed, loaded from another source, or needs its own authorization.
- **Abstract types need type resolution:** every interface and union needs `__resolveType` (or `isTypeOf`, or the framework's equivalent), and returned objects must carry enough data to decide the concrete type.
- **Respect nullability:** returning `null` for a non-null field becomes an error that nulls the parent. Match the schema's nullability in the code, and do not make a field non-null to avoid null checks.
- **Expected errors as data, unexpected errors masked:** return payload unions or error fields for business failures. Let unexpected exceptions reach the framework's error masking, so clients see a generic message and an `extensions.code`, never stack traces or SQL.
- **Bound every list:** apply the schema's page size cap in the resolver or service, even when the client omits `first`.

## Workflow

1. Change the SDL or code-first types first, then regenerate resolver types.
2. Implement the resolver against the service layer, with context-based auth and per-request loaders.
3. If the SDL changed, lint it (skip when the CLI is unavailable):
   - Run wg-skills `schema lint` (file `./schema.graphql`).
4. Validate a representative operation against the schema:
   - Run wg-skills `query validate` (schema `./schema.graphql`, operation `./get-order.graphql`, variables `./vars.json`).
5. Run the project's type checker and tests, and execute the operation in-process (see `graphql-testing`). Report the files changed and which checks ran.

## High-Impact Pitfalls

- **Global DataLoader instances:** a loader created at module load caches results across users and bypasses authorization. Create loaders in the context factory.
- **Awaiting inside loops:** `for (const id of ids) await load(id)` serializes calls and defeats batching. Map to promises and await them together.
- **Federated entities without `__resolveReference`:** each entity type a subgraph owns needs a reference resolver that loads by key, ideally through a DataLoader, since the router sends many representations in one `_entities` call.
- **Leaking internals through errors:** turning off error masking in production, or putting exception messages in `extensions`, exposes table names and stack traces.
- **Code-first drift:** in code-first projects, commit the printed SDL and check it in CI so schema changes show up in review.

## References (Load Conditionally, 1 Hop Only)

- Read [references/node-frameworks.md](references/node-frameworks.md) ONLY when writing resolvers in Apollo Server, GraphQL Yoga, Pothos, or NestJS.
- Read [references/go-python-jvm-dotnet.md](references/go-python-jvm-dotnet.md) ONLY when writing resolvers in gqlgen, Strawberry, graphql-java/DGS, Spring for GraphQL, or Hot Chocolate.
- Read [references/subscriptions-uploads-errors.md](references/subscriptions-uploads-errors.md) ONLY when adding subscriptions, file uploads, or custom error handling.
