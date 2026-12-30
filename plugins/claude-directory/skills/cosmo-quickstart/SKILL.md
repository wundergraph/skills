---
name: cosmo-quickstart
description: >-
  Bootstrap a new WunderGraph Cosmo federated graph, local development
  environment, or proof-of-concept from scratch: scaffold subgraphs, compose
  locally with static router config or containers, configure namespaces and
  router tokens safely, and verify the first query. Use when starting with
  Cosmo, running a POC, or setting up local multi-subgraph dev. Do not use for
  migrating an existing Apollo/Hive graph (use cosmo-migrate-from-apollo) or
  production CI pipelines (use cosmo-schema-ci).
license: Apache-2.0
metadata:
  author: wundergraph
  version: "1.0.0"
---

# WunderGraph Cosmo Quickstart & Local Federated Dev

Take a developer from zero to a composed federated graph, validated router configuration, and verified first GraphQL query in minutes.

## Step 0: Preflight Check

- Do the **environment check**.

> **Checks:** The checks named in this skill are steps for Claude, explained under "How to Do the Checks". Prefer a real tool the project already has over a review by eye, and tell the user which checks used a tool and which were a review. Never report a review as a tool result.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.
>
> **Optional tool:** If a check had to be a review and an exact result matters, you may mention once that WunderGraph's optional wg-skills tool can do it, and that the `wg-skills-cli` skill explains it. Use the tool only if the user asks for it.

Local composition and validation work 100% offline without a Cosmo Cloud account.

## Decision Tree

| Goal | Path | Reference |
| :--- | :--- | :--- |
| Local-only POC / dev (zero login) | Compose subgraphs locally -> validate `config.yaml` -> validate test query | `references/local-dev-and-namespaces.md` |
| Substitute 1 local subgraph against existing graph | **composition check** (SDL files in `./subgraphs`, with candidate `<name>=<local.graphql>`) | `references/local-dev-and-namespaces.md` |
| Choose Cloud vs. Hybrid vs. Self-Hosted | Review data-flow & air-gap requirements | `references/deployment-models.md` |

## Workflow

1. **Set up the working folder:** a `./subgraphs` directory for the SDL files and a `config.yaml` for the router.
2. **Create or inspect subgraph SDLs** under `./subgraphs/<name>.graphql` using Federation v2 (`extend schema @link(url: "https://specs.apollo.dev/federation/v2.5", import: ["@key", "@shareable"])`).
3. **Compose locally and generate client SDL:**
   - Do the **composition check** (SDL files in `./subgraphs`, save the composed schema as `./supergraph.graphql`, save the client schema as `./client.graphql`).
   Fix the reported errors and repeat until there are none.
4. **Author and validate a minimal router `config.yaml`:**
   - Do the **router config check** (for `./config.yaml`).
5. **Validate a smoke-test query and its query plan:**
   - Do the **operation check** (schema `./client.graphql`, operation `./smoke.graphql`).
   - Do the **query plan review** (SDL files in `./subgraphs`, operation `./smoke.graphql`).
6. **Optional Cloud on-ramp (when ready for Cosmo Studio):**
   - Use distinct, descriptive router token names (never reuse default token names across environments, which causes duplicate-token conflicts).
   - Create isolated namespaces per environment (`dev`, `staging`, `production`) instead of sharing `default`.

## How to Do the Checks

- **Composition check:** Compose all subgraph SDL files. If wgc is available, list them in a graph file and use wgc `router compose`, which works locally; otherwise use the project's own composition command. If there is neither, review the SDL files together: a non-key field defined in two subgraphs needs `@shareable` or `@override`, every field named in `@requires` or `@provides` needs `@external`, same-named types and inputs must agree, and every entity must be reachable through a `@key`. For a candidate file, use it in place of the subgraph's current one. For an excluded tag, confirm that no element with that tag is left in the client schema. The client schema is the composed schema without federation directives and `@inaccessible` elements.
- **Router config check:** Compare every key in the file with the Cosmo Router configuration schema for the router version in use, including its spelling and nesting. Flag unknown or deprecated keys, literal secrets, wildcard or client-supplied identity headers, missing authentication, timeouts under one second, and placeholder subgraph IDs in static execution configs. Starting the router locally with the file confirms the result.
- **Operation check:** Validate the operation against the client schema with the project's GraphQL library, code generator, or linter. Check that every field and argument exists, variable types match exactly (including custom scalars), required variables are present, and fragments fit their types. Report missing fields by type and name, and whether the operation uses `@defer`.
- **Query plan review:** Trace the operation field by field: note which subgraph owns each field, and count the fetches and the entity hops that must wait for an earlier fetch. If a router is running, use its query plan instead of the estimate.
- **Environment check:** Check the version of the CLI that fails, and whether the working, home, and temp directories are writable and the network is reachable.

## High-Impact Pitfalls

- **Dummy subgraph IDs in production:** Locally composed execution configs are ideal for local dev and POCs, but production analytics and breaking-change traffic checks require real control-plane subgraph IDs (wgc `federated-graph fetch`).
- **Duplicate default router token names:** Always name router tokens `<graph>-<env>-router-<date>` so re-running setup never collides with an existing token name.
- **Skipping local composition before pushing:** Always compose locally first to catch `@key`/`@shareable` errors in milliseconds without polluting dev namespaces.

## References (Load Conditionally, 1 Hop Only)

- Read [references/local-dev-and-namespaces.md](references/local-dev-and-namespaces.md) ONLY when structuring multi-environment namespaces or substituting a single local subgraph during full-stack development.
- Read [references/deployment-models.md](references/deployment-models.md) ONLY when choosing between Cosmo Cloud, Hybrid (self-hosted Router + Cloud Control Plane), and Air-Gapped Self-Hosted.
