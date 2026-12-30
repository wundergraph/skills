# WunderGraph GraphQL & Cosmo Skills

Claude helps you design, build, test, and speed up GraphQL APIs. Five skills work with any GraphQL server or client, with or without federation. Eleven more cover WunderGraph Cosmo, the open-source platform for federated GraphQL.

The plugin contains only Markdown guidance: no scripts, hooks, or servers. You need no account.

## Try It

- "Review `schema.graphql` for nullability, naming, and pagination problems."
- "This GraphQL query is slow. Check the resolvers for N+1 database calls and add batching."
- "My `orders` and `products` subgraphs no longer compose. Find out why and fix the SDL."
- "Write a typed query for the product page, and a test with mocked data."
- "Check my Cosmo Router `config.yaml` for unsafe header forwarding and missing authentication."

## Skills

### Any GraphQL project

- **graphql-schema-and-federation:** Design and review schemas and Federation v2 subgraphs, and fix composition errors.
- **graphql-server-resolvers:** Write and debug resolvers in Apollo Server, Yoga, Pothos, NestJS, gqlgen, Strawberry, DGS, and Hot Chocolate.
- **graphql-performance-and-dataloader:** Find N+1 problems, add DataLoader batching, and guard it with query-count tests.
- **graphql-client-and-context:** Write typed operations for Apollo Client, urql, and Relay, and explore large schemas without reading all of them.
- **graphql-testing:** Test resolvers, operations, federated entities, and clients with schema-typed mocks.

### WunderGraph Cosmo

- **cosmo-quickstart:** Start a federated graph and run it locally.
- **cosmo-migrate-from-apollo:** Move a supergraph, router config, and CI from Apollo GraphOS, Hive, or AppSync.
- **cosmo-schema-ci:** Set up schema checks and publishing in CI, and triage breaking changes.
- **cosmo-connect:** Bring REST, gRPC, and SOAP services into the graph.
- **cosmo-router-ops:** Configure, observe, and upgrade Cosmo Router.
- **cosmo-router-security:** Set up JWT authentication, scopes, header rules, persisted operations, and limits.
- **cosmo-mcp-and-agent-gateway:** Expose chosen GraphQL operations to AI agents as MCP tools.
- **cosmo-governance-and-hub:** Manage schema proposals, lint rules, and contracts.
- **cosmo-feature-flags:** Roll out subgraph changes gradually, and roll them back.
- **cosmo-streams:** Build subscriptions on Kafka, NATS, or Redis.
- **cosmo-doctor:** Diagnose failing commands, access problems, and failing queries.

### Optional tool

- **wg-skills-cli:** Run exact local checks with WunderGraph's command-line tool, if you choose to install it.

## Checks

Each skill explains the checks it uses. Claude does them with tools your project already has, such as its GraphQL linter, code generator, or tests, or by reviewing the files, and tells you which way it did each one.

Some Cosmo workflows use `wgc`, WunderGraph's Cosmo command-line tool, if you have it. Its composition check works locally. Checking or publishing a schema sends it to the Cosmo control plane you are signed in to, and Claude asks before each such action.

## Optional: Exact Checks with wg-skills

Without a matching tool in your project, Claude does some checks by reading your files. `wg-skills`, WunderGraph's open-source command-line tool, does them exactly, on your machine: composing subgraphs, validating operations and router config, comparing query plans, and more. The skills work without it, and the plugin never installs it. If you want it, install it yourself with one of these:

```sh
brew install wundergraph/tap/wg-skills
npm install -g @wundergraph/skills-cli@1.3.0
```

Then ask Claude to use it, for example: "Compose my subgraphs with wg-skills." The source code is at https://github.com/wundergraph/skills.

**What it sends:** when you run it yourself, `wg-skills` sends usage events without schemas, file paths, or arguments (with your Cosmo organization ID if you are signed in to Cosmo Cloud or have set it) and downloads updates for WunderGraph skills installed outside this plugin. Set `WG_OFFLINE=1` to turn both off. Claude always sets it when it runs the tool for this plugin.

## Data & Privacy

The plugin itself collects no data and contacts no service.

## Support

Questions and problems: https://github.com/wundergraph/skills/issues

## License

Apache-2.0 — see [LICENSE](LICENSE).
