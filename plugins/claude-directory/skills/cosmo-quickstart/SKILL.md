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
compatibility: >-
  Works offline for local composition/config with wg-skills >= 1.0.0; optional
  wgc CLI for Cosmo Cloud onboarding.
metadata:
  author: wundergraph
  version: "1.0.0"
  min-cli-version: "1.0.0"
---

# WunderGraph Cosmo Quickstart & Local Federated Dev

Take a developer from zero to a composed federated graph, validated router configuration, and verified first GraphQL query in minutes.

## Step 0: Preflight Check

- Run wg-skills `doctor`.

> **Using wg-skills:** The wg-skills checks named in this skill belong to WunderGraph's optional, separately obtained command-line tool (1.0.0 or later). Use it only if it is already available and the user agrees: before the first check in a conversation, say that it is a local WunderGraph tool and what it will check, and ask. Do not obtain or update it yourself. Run each check with the inputs listed, ask for JSON output, and set the environment variable WG_OFFLINE to 1 on every run so that the tool sends and downloads nothing. Use its built-in command reference only to look up syntax. If it is not available or the user declines, continue with the guidance here and tell the user which checks did not run.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.

Check `data.credentialsStatus` and `data.cliVersion`. Local composition and validation work 100% offline without a Cosmo Cloud account.

## Decision Tree

| Goal | Path | Reference |
| :--- | :--- | :--- |
| Local-only POC / dev (zero login) | Compose subgraphs locally -> validate `config.yaml` -> validate test query | `references/local-dev-and-namespaces.md` |
| Substitute 1 local subgraph against existing graph | wg-skills `router compose` (dir `./subgraphs`, override `<name>=<local.graphql>`) | `references/local-dev-and-namespaces.md` |
| Choose Cloud vs. Hybrid vs. Self-Hosted | Review data-flow & air-gap requirements | `references/deployment-models.md` |

## Workflow

1. **Set up the working folder:** a `./subgraphs` directory for the SDL files and a `config.yaml` for the router.
2. **Create or inspect subgraph SDLs** under `./subgraphs/<name>.graphql` using Federation v2 (`extend schema @link(url: "https://specs.apollo.dev/federation/v2.5", import: ["@key", "@shareable"])`).
3. **Compose locally and generate client SDL:**
   - Run wg-skills `router compose` (dir `./subgraphs`, out-sdl `./supergraph.graphql`, out-client-sdl `./client.graphql`).
   If exit `3`, fix reported diagnostics and re-run until exit `0`.
4. **Author and validate a minimal router `config.yaml`:**
   - Run wg-skills `router config validate` (file `./config.yaml`).
5. **Validate a smoke-test query and its query plan:**
   - Run wg-skills `query validate` (schema `./client.graphql`, operation `./smoke.graphql`).
   - Run wg-skills `plan` (dir `./subgraphs`, operation `./smoke.graphql`).
6. **Optional Cloud on-ramp (when ready for Cosmo Studio):**
   - Use distinct, descriptive router token names (never reuse default token names across environments, which causes duplicate-token conflicts).
   - Create isolated namespaces per environment (`dev`, `staging`, `production`) instead of sharing `default`.

## High-Impact Pitfalls

- **Dummy subgraph IDs in production:** Locally composed execution configs are ideal for local dev and POCs, but production analytics and breaking-change traffic checks require real control-plane subgraph IDs (wgc `federated-graph fetch`).
- **Duplicate default router token names:** Always name router tokens `<graph>-<env>-router-<date>` so re-running setup never collides with an existing token name.
- **Skipping local composition before pushing:** Always compose locally first to catch `@key`/`@shareable` errors in milliseconds without polluting dev namespaces.

## References (Load Conditionally, 1 Hop Only)

- Read [references/local-dev-and-namespaces.md](references/local-dev-and-namespaces.md) ONLY when structuring multi-environment namespaces or substituting a single local subgraph during full-stack development.
- Read [references/deployment-models.md](references/deployment-models.md) ONLY when choosing between Cosmo Cloud, Hybrid (self-hosted Router + Cloud Control Plane), and Air-Gapped Self-Hosted.
