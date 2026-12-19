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
compatibility: >-
  Works 100% offline with wg-skills >= 1.0.0 for router config security audits,
  auth scope coverage, JWT inspection, and persisted operation hashing.
metadata:
  author: wundergraph
  version: "1.0.0"
  min-cli-version: "1.0.0"
---

# Cosmo Router Security: Auth, Headers, Persisted Ops & Demand Control

Harden internet-facing and internal federated graphs deterministically with verified JWT/scope coverage, spoof-proof header rules, and staged persisted-operation enforcement.

## Step 0: Preflight Check

- Run wg-skills `version`.

> **Using wg-skills:** The wg-skills checks named in this skill belong to WunderGraph's optional, separately obtained command-line tool (1.0.0 or later). Use it only if it is already available and the user agrees: before the first check in a conversation, say that it is a local WunderGraph tool and what it will check, and ask. Do not obtain or update it yourself. Run each check with the inputs listed, ask for JSON output, and set the environment variable WG_OFFLINE to 1 on every run so that the tool sends and downloads nothing. Use its built-in command reference only to look up syntax. If it is not available or the user declines, continue with the guidance here and tell the user which checks did not run.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.

## Decision Tree

| Task | Command | Reference (Load Only If Needed) |
| :--- | :--- | :--- |
| Audit router config for header spoofing & hardcoded secrets | wg-skills `router config validate` (file `./config.yaml`) | `references/auth-and-headers.md` |
| Audit `@authenticated` / `@requiresScopes` coverage & unprotected mutations | wg-skills `auth scopes` (schema `./schema.graphql`, require-mutation-auth) | `references/auth-and-headers.md` |
| Decode JWT header/claims/scopes offline | wg-skills `auth test-token` (token-env `TEST_JWT`) | `references/auth-and-headers.md` |
| Hash client operations / convert Apollo PQ manifest | wg-skills `operations hash` (ops-dir `./operations`) | `references/persisted-ops-and-demand-control.md` |

## Workflow

1. **Audit schema authorization coverage:**
   - Run wg-skills `auth scopes` (schema `./client.graphql`, require-mutation-auth).
   - Exit `3` (`AUTH_COVERAGE_FAILED`): inspect `error.diagnostics[]` for every unprotected `Mutation` root field and add `@authenticated` or `@requiresScopes`.
2. **Validate router YAML security rules (headers, CORS, JWKS, secrets):**
   - Run wg-skills `router config validate` (file `./config.yaml`).
   - Exit `3` (`ROUTER_CONFIG_INVALID`): immediately fix `ROUTER_HEADER_SPOOFING_RISK` (never propagate wildcard `.*` or client-supplied `x-internal-*`/`x-user-*` headers) and `ROUTER_HARDCODED_EXPORTER_SECRET`.
3. **Generate & verify persisted operation allowlists:**
   - Run wg-skills `operations validate` (schema `./client.graphql`, ops-dir `./operations`).
   - Run wg-skills `operations hash` (ops-dir `./operations`).
   Roll out persisted operations per client in stages: `log_unknown` first -> monitor misses -> switch to strict enforcement (`security.block_non_persisted_operations.enabled: true`).
4. **Closed-loop verification gate:** Confirm `router config validate`, `auth scopes` (require-mutation-auth), and `operations validate` all exit `0`.

## High-Impact Pitfalls

- **Propagating internal headers directly from untrusted clients:** Rules like `op: propagate, matching: ".*"` or `named: "x-user-id"` allow callers to spoof identity headers. Always allowlist safe client headers explicitly and set trusted identity headers from verified JWT claims (`op: set`).
- **Assuming persisted operation hashes alone stop scraping:** Knowing a hash still lets an attacker execute that allowlisted operation; combine persisted operations with short-lived client tokens, rate limits, and cost controls on public graphs.
- **Passing raw tokens on CLI flags:** Always pass JWTs via token-env `<ENV_VAR>` or `token-stdin`.

## References (Load Conditionally, 1 Hop Only)

- Read [references/auth-and-headers.md](references/auth-and-headers.md) ONLY when configuring JWKS/JWK `use` checks, per-subgraph header allowlists, or CORS rules.
- Read [references/persisted-ops-and-demand-control.md](references/persisted-ops-and-demand-control.md) ONLY when planning staged persisted-operation enforcement or cost/complexity rate limits.
