---
name: cosmo-mcp-and-agent-gateway
description: >-
  Expose a GraphQL supergraph to AI agents through the Cosmo Router MCP Gateway:
  curate focused operation-based MCP tools, enforce 64-character tool names and
  <=50-tool caps, configure MCP OAuth 2.1 and per-agent scopes, isolate agent
  contracts, and block arbitrary mutations. Use when configuring Router MCP
  tools or governing AI agent API access. Do not use for writing frontend client
  code (use graphql-client-and-context) or general router JWT/CORS setup (use
  cosmo-router-security).
license: Apache-2.0
compatibility: >-
  Works offline with wg-skills >= 1.0.0; MCP OAuth 2.1 requires Cosmo Router
  >= 0.308.0.
metadata:
  author: wundergraph
  version: "1.0.0"
  min-cli-version: "1.0.0"
---

# Cosmo Router MCP Gateway & Agent Access Governance

Expose a curated, safe, least-privilege tool surface from your federated graph to AI agents with deterministic validation, OAuth 2.1 enforcement, and strict tool-count hygiene.

## Step 0: Preflight & Router Version Check

- Run wg-skills `version`.

> **Using wg-skills:** The wg-skills checks named in this skill belong to WunderGraph's optional, separately obtained command-line tool (1.0.0 or later). Use it only if it is already available and the user agrees: before the first check in a conversation, say that it is a local WunderGraph tool and what it will check, and ask. Do not obtain or update it yourself. Run each check with the inputs listed, ask for JSON output, and set the environment variable WG_OFFLINE to 1 on every run so that the tool sends and downloads nothing. Use its built-in command reference only to look up syntax. If it is not available or the user declines, continue with the guidance here and tell the user which checks did not run.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.

**Version Gate:** Router MCP OAuth 2.1 applies to the **Cosmo Router MCP Gateway** (not the CLI/platform MCP) and requires **Cosmo Router >= 0.308.0**.

## Workflow

1. **Scope the graph surface per agent persona using tag contracts:**
   - Run wg-skills `router compose` (dir `./subgraphs`, tag-exclude `internal`, out-client-sdl `./agent-schema.graphql`).
   Never grant a single agent unrestricted access to the entire enterprise supergraph.
2. **Curate small, paginated, named GraphQL operations** under `./mcp-ops/*.graphql`:
   - Keep each tool focused on one high-signal agent job with compact, bounded responses.
   - Keep every operation name **unique** and **`<= 64` characters** (cross-model tool-name limit).
   - Keep each MCP endpoint **`<= 50` tools** (LLM tool-selection accuracy degrades sharply above 50 tools).
   - Exclude GraphQL mutations by default unless explicitly creating a write-scoped agent endpoint.
3. **Validate the MCP operation catalog deterministically:**
   - Run wg-skills `mcp validate` (schema `./agent-schema.graphql`, ops-dir `./mcp-ops`).
   - Exit `0`: all MCP tools are schema-valid, uniquely named, `<= 64` chars, and respect read-only mutation policy.
   - Exit `3` (`MCP_VALIDATION_FAILED`): fix every diagnostic (`MCP_TOOL_NAME_TOO_LONG`, `MCP_MUTATION_BLOCKED`, `MCP_DUPLICATE_TOOL_NAME`, or schema field errors) and re-run until exit `0`.
4. **Validate Router MCP & OAuth 2.1 configuration:**
   - Run wg-skills `router config validate` (file `./config.yaml`, router-version `0.310.0`).
   - Catches `ROUTER_MCP_OAUTH_VERSION_TOO_OLD` if targeting Router `< 0.308.0`.
5. **Verify token scope encoding offline** (if debugging MCP 403s):
   - Run wg-skills `auth test-token` (token-env `MCP_TEST_JWT`).
   Confirm `scopeFormat` (`space-delimited-string` vs. `array(scp)`) and exact scope count.

## High-Impact Pitfalls

- **Exposing >50 MCP tools on one server:** LLMs lose routing accuracy when too many overlapping tools compete in `tools/list`. Partition into per-domain or per-role MCP endpoints backed by contracts.
- **Operation names exceeding 64 characters:** Model tool-calling APIs reject tool names >64 characters at registration time.
- **Confusing Router MCP Gateway with IDE/Platform MCP:** OAuth 2.1 on `mcp.oauth` configures the Cosmo Router's schema/operation MCP Gateway, not the local developer wgc `mcp` server.
- **Exposing mutations accidentally:** Keep read-only agent endpoints strictly mutation-free (`mcp validate` enforces this by default without `allow-mutations`).

## References (Load Conditionally, 1 Hop Only)

- Read [references/mcp-tool-curation-and-oauth.md](references/mcp-tool-curation-and-oauth.md) ONLY when designing per-agent OAuth 2.1 scopes, isolated agent routers, or MCP access audit logging.
