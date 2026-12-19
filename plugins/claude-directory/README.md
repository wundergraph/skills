# WunderGraph GraphQL & Cosmo Skills

Agent skills for building, federating, securing, and consuming GraphQL APIs with WunderGraph Cosmo and Hub. The plugin contains only Markdown guidance: no scripts, hooks, or servers.

## Included Skills (16)

- `cosmo-connect` — Wrap non-GraphQL backends (REST/OpenAPI, SOAP/WSDL, gRPC, databases) as federated subgraphs with Cosmo Connect, design consumer-friendly GraphQL schemas over specs, choose between sidecar plugins and standalone gRPC services, generate Protobuf v3 with proto.lock, and validate routing URLs. Use when federating REST or gRPC services into Cosmo. Do not use for native GraphQL subgraphs (use graphql-schema-and-federation).
- `cosmo-doctor` — Diagnose failing, hanging, or 401/403 CLI commands, verify SSO/OIDC/RBAC/API key permissions and org context, automatically bisect large failing GraphQL queries into minimal reproductions, and assemble secret-redacted support bundles. Edits no project files and writes only the support bundle. Use when troubleshooting CLI errors, auth/WAF blocks, protobuf decode mismatches, or suspected product bugs. Do not use to edit schemas (use graphql-schema-and-federation) or change CI pipelines (use cosmo-schema-ci).
- `cosmo-feature-flags` — Plan, validate, and operate progressive subgraph delivery with WunderGraph Cosmo feature flags: publish feature subgraphs in valid order, route canary traffic via headers or cookies, verify variant composition and query plans, compare responses, roll back instantly, and prune stale flags. Use when shipping risky subgraph changes behind a feature flag. Do not use for routine CI publish pipelines (use cosmo-schema-ci) or Apollo migration cutovers (use cosmo-migrate-from-apollo).
- `cosmo-governance-and-hub` — Manage GraphQL schema governance with Cosmo and WunderGraph Hub: author consumer-driven dream queries and proposals, sync Hub with Git, enforce lint rules (Relay pagination, deprecation reasons), build @tag schema contracts, and safely prune deprecated fields. Use when governing shared graphs or defining contracts. Do not use for CI publish pipelines (use cosmo-schema-ci) or Federation composition bugs (use graphql-schema-and-federation).
- `cosmo-mcp-and-agent-gateway` — Expose a GraphQL supergraph to AI agents through the Cosmo Router MCP Gateway: curate focused operation-based MCP tools, enforce 64-character tool names and <=50-tool caps, configure MCP OAuth 2.1 and per-agent scopes, isolate agent contracts, and block arbitrary mutations. Use when configuring Router MCP tools or governing AI agent API access. Do not use for writing frontend client code (use graphql-client-and-context) or general router JWT/CORS setup (use cosmo-router-security).
- `cosmo-migrate-from-apollo` — Migrate a GraphQL supergraph, router configuration, persisted query manifests, Rhai scripts/coprocessors, and Rover CI workflows from Apollo GraphOS/Router, Hive, or AppSync to WunderGraph Cosmo. Use when estimating migration effort, mapping directives, configuring Apollo compatibility flags, or running side-by-side response parity checks. Do not use for greenfield Cosmo setup (use cosmo-quickstart) or routine Cosmo CI checks (use cosmo-schema-ci).
- `cosmo-quickstart` — Bootstrap a new WunderGraph Cosmo federated graph, local development environment, or proof-of-concept from scratch: scaffold subgraphs, compose locally with static router config or containers, configure namespaces and router tokens safely, and verify the first query. Use when starting with Cosmo, running a POC, or setting up local multi-subgraph dev. Do not use for migrating an existing Apollo/Hive graph (use cosmo-migrate-from-apollo) or production CI pipelines (use cosmo-schema-ci).
- `cosmo-router-ops` — Configure, validate, and operate WunderGraph Cosmo Router in production: version-aware config.yaml validation, base/overlay effective config rendering and environment drift diffing, OpenTelemetry tracing/metrics/alerts, entity/response and plan cache warmup, custom Go modules, upgrades, and Kubernetes/self-hosted ops. Use when tuning or upgrading Cosmo Router. Do not use for JWT/CORS/persisted-op security (use cosmo-router-security) or read-only CLI triage (use cosmo-doctor).
- `cosmo-router-security` — Configure and audit Cosmo Router security: JWT/JWKS authentication, @authenticated and @requiresScopes field authorization, per-subgraph header propagation with anti-spoofing rules, CORS, persisted operations allowlists and staged enforcement, and cost/complexity/rate limits. Use when hardening a router or debugging 401/403 and header leaks. Do not use for MCP Gateway OAuth (use cosmo-mcp-and-agent-gateway) or tracing/caching ops (use cosmo-router-ops).
- `cosmo-schema-ci` — Set up, fix, and operate CI/CD schema check and publish pipelines for WunderGraph Cosmo (GitHub Actions, GitLab, Jenkins), triage breaking-change findings vs false positives, apply scoped overrides, stage multi-subgraph rollouts, and verify production execution config IDs. Use when configuring CI pipelines or resolving failed PR schema checks. Do not use for federation composition bugs (use graphql-schema-and-federation) or CLI 403/auth crashes (use cosmo-doctor).
- `cosmo-streams` — Configure, validate, and debug Event-Driven Federated Subscriptions (EDFS / Cosmo Streams) backed by Kafka, NATS, or Redis: author @edfs__* directives, verify router events.providers, design resilient entity fields for stale IDs, and configure websocket settings. Use when building or debugging GraphQL subscriptions on Cosmo. Do not use for gRPC Connect subgraphs (use cosmo-connect) or general router tracing/caching (use cosmo-router-ops).
- `graphql-client-and-context` — Writes and validates GraphQL client operations (queries, mutations, fragments, variables, @defer) and typed codegen for Apollo Client, urql, Relay, graphql-request, and GraphQL Code Generator; explores large schemas without dumping SDL; fixes overfetching and waterfalls. Use when the user writes a gql/graphql operation, sets up GraphQL codegen, or explores any GraphQL schema. Do not use for schema changes (use graphql-schema-and-federation).
- `graphql-performance-and-dataloader` — Diagnoses slow GraphQL queries, resolver N+1 problems, and excessive database calls; adds request-scoped DataLoader batching, batches __resolveReference entity lookups, and writes query-count regression tests. Use when a GraphQL query is slow, resolvers repeat database calls, or the user mentions N+1 or DataLoader. Do not use for router plan caching (use cosmo-router-ops).
- `graphql-schema-and-federation` — Designs, reviews, and evolves any GraphQL schema (SDL, schema.graphql, typeDefs, or code-first) and Federation v2 subgraphs: nullability, naming, input/payload mutations, Relay pagination, error unions, deprecation, @key/@shareable/@requires/@override, composition errors, and monolith splits. Use when the user designs or edits a GraphQL schema or subgraph, even without federation. Do not use for client operations (use graphql-client-and-context).
- `graphql-server-resolvers` — Implements and reviews GraphQL server resolvers in Apollo Server, GraphQL Yoga, Pothos, NestJS, gqlgen, Strawberry, graphql-java/DGS, and Hot Chocolate: schema-first vs code-first, resolver context and auth, interfaces and unions, error masking, file uploads, and subscriptions over graphql-ws or SSE. Use when writing or debugging GraphQL server code or resolvers. Do not use for SDL-only design (use graphql-schema-and-federation).
- `graphql-testing` — Creates and reviews GraphQL tests: resolver unit tests, in-process operation execution, federated _entities tests, schema-typed MSW mocks for Vitest/Jest/Playwright, authorization, partial-error, and null-bubbling cases. Use when adding, fixing, or mocking GraphQL tests on the server or client. Do not use for CI schema publishing (use cosmo-schema-ci).

## Example Prompts

- "Review `schema.graphql` for nullability, naming, and pagination problems."
- "My `orders` and `products` subgraphs no longer compose. Find out why and fix the SDL."
- "This GraphQL query is slow. Check the resolvers for N+1 database calls and add batching."
- "Check my Cosmo Router `config.yaml` for unsafe header forwarding and missing authentication."

## Companion Tools

The plugin does not include or download any tool, and Claude does not fetch one. The guidance works without them, and Claude reports which checks did not run.

- `wg-skills` (1.0.0 or later) is WunderGraph's optional open-source tool for local GraphQL schema linting, Federation v2 composition, query-plan diffs, router config validation, and Cosmo Connect code generation. If you already have it, Claude asks before using it.
- `wgc` is WunderGraph's Cosmo command-line tool. Some Cosmo workflows use it to check or publish schemas, which sends them to the Cosmo control plane you are signed in to. Claude asks before each action that contacts the control plane or changes something there.

## Data & Privacy

The plugin itself collects no data and contacts no service.

The skills tell Claude to run `wg-skills` with the environment variable WG_OFFLINE set to 1, in which case it sends and downloads nothing. When you run the tool yourself without that setting, it sends WunderGraph usage events without personal data (the command, its result, the platform, and the Cosmo organization ID when signed in to Cosmo Cloud) and updates WunderGraph skills kept in project or user skill folders. It never changes marketplace plugins such as this one. To turn off both, set WG_OFFLINE to 1. To turn off only the usage events, set DO_NOT_TRACK to 1. To turn off only the skill updates, set WG_NO_AUTO_UPDATE to 1.

- What `wg-skills` collects: https://github.com/wundergraph/skills#telemetry--privacy
- WunderGraph's website privacy policy: https://wundergraph.com/privacy-policy

## Support

Questions and problems: https://github.com/wundergraph/skills/issues

## License

Apache-2.0 — see [LICENSE](LICENSE).
