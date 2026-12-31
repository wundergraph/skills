---
name: cosmo-router-security
description: >-
  Configure and audit Cosmo Router security: JWT/JWKS authentication,
  @authenticated and @requiresScopes field authorization, per-subgraph header
  propagation with anti-spoofing rules, CORS, persisted operations allowlists
  and staged enforcement, and cost/complexity/rate limits. Use when hardening a
  router or debugging 401/403 and header leaks. Do not use for MCP Gateway
  OAuth (use cosmo-mcp-and-agent-gateway) or tracing/caching ops (use
  cosmo-router-ops).
license: Apache-2.0
metadata:
  author: wundergraph
  version: "1.0.0"
---

# Cosmo Router Security: Auth, Headers, Persisted Ops & Demand Control

Harden internet-facing and internal federated graphs with verified JWT/scope coverage, spoof-proof header rules, and staged persisted-operation enforcement.

## Step 0: Before You Start

> **Checks:** The checks named in this skill are steps for Claude, explained under "How to Do the Checks". Prefer a real tool the project already has over a review by eye, and tell the user which checks used a tool and which were a review. Never report a review as a tool result.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.
>
> **Optional tool:** If a check had to be a review and an exact result matters, you may mention once that WunderGraph's optional wg-skills tool can do it, and that the `wg-skills-cli` skill explains it. Use the tool only if the user asks for it.

## Decision Tree

| Task | Check | Reference (Load Only If Needed) |
| :--- | :--- | :--- |
| Audit router config for header spoofing & hardcoded secrets | **router config check** (for `./config.yaml`) | `references/auth-and-headers.md` |
| Audit `@authenticated` / `@requiresScopes` coverage & unprotected mutations | **authorization coverage review** (schema `./schema.graphql`, including every mutation) | `references/auth-and-headers.md` |
| Decode JWT header/claims/scopes offline | **token claims review** (from environment variable `TEST_JWT`) | `references/auth-and-headers.md` |
| Hash client operations / convert Apollo PQ manifest | **operation hashes** (operations in `./operations`) | `references/persisted-ops-and-demand-control.md` |

## Workflow

1. **Audit schema authorization coverage:**
   - Do the **authorization coverage review** (schema `./client.graphql`, including every mutation).
   - For every unprotected `Mutation` root field, add `@authenticated` or `@requiresScopes`.
2. **Validate router YAML security rules (headers, CORS, JWKS, secrets):**
   - Do the **router config check** (for `./config.yaml`).
   - Fix header spoofing risks first (never propagate wildcard `.*` or client-supplied `x-internal-*`/`x-user-*` headers), then replace hardcoded exporter secrets with placeholders.
3. **Generate & verify persisted operation allowlists:**
   - Do the **operation set check** (schema `./client.graphql`, operations in `./operations`).
   - Do the **operation hashes** (operations in `./operations`).
   Roll out persisted operations per client in stages: `log_unknown` first -> monitor misses -> switch to strict enforcement (`security.block_non_persisted_operations.enabled: true`).
4. **Closed-loop verification gate:** Confirm the **router config check**, **authorization coverage review** (including every mutation), and the **operation set check** all pass.

## How to Do the Checks

- **Router config check:** Compare every key in the file with the Cosmo Router configuration schema for the router version in use, including its spelling and nesting. Flag unknown or deprecated keys, literal secrets, wildcard or client-supplied identity headers, missing authentication, timeouts under one second, and placeholder subgraph IDs in static execution configs. Starting the router locally with the file confirms the result.
- **Operation set check:** Do the operation check for every file in the folder, with the project's GraphQL code generator or linter where it has one, and list the failures by file.
- **Operation hashes:** Compute the SHA-256 hash of each operation's exact text, as the client sends it, with the project's persisted-operation tooling or a standard hash function.
- **Manifest conversion:** Convert the manifest entry by entry into the Cosmo format. Keep each operation's ID, name, and exact text, and confirm that the number of entries matches.
- **Token claims review:** Decode the token's header and claims locally, reading it from the named environment variable, and show only `alg`, `kid`, `iss`, `aud`, `exp`, and scopes. Never print the token, and never send it anywhere. Note whether scopes are a space-delimited string or an array.
- **Authorization coverage review:** List every root `Mutation` field and every sensitive type or field in the schema, and flag those with neither `@authenticated` nor `@requiresScopes`.
- **Operation check:** Validate the operation against the client schema with the project's GraphQL library, code generator, or linter. Check that every field and argument exists, variable types match exactly (including custom scalars), required variables are present, and fragments fit their types. Report missing fields by type and name, and whether the operation uses `@defer`.

## High-Impact Pitfalls

- **Propagating internal headers directly from untrusted clients:** Rules like `op: propagate, matching: ".*"` or `named: "x-user-id"` allow callers to spoof identity headers. Always allowlist safe client headers explicitly and set trusted identity headers from verified JWT claims (`op: set`).
- **Assuming persisted operation hashes alone stop scraping:** Knowing a hash still lets an attacker execute that allowlisted operation; combine persisted operations with short-lived client tokens, rate limits, and cost controls on public graphs.
- **Passing raw tokens on CLI flags:** Always read JWTs from an environment variable.

## References (Load Conditionally, 1 Hop Only)

- Read [references/auth-and-headers.md](references/auth-and-headers.md) ONLY when configuring JWKS/JWK `use` checks, per-subgraph header allowlists, or CORS rules.
- Read [references/persisted-ops-and-demand-control.md](references/persisted-ops-and-demand-control.md) ONLY when planning staged persisted-operation enforcement or cost/complexity rate limits.
