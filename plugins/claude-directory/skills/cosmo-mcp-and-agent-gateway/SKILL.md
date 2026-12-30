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
metadata:
  author: wundergraph
  version: "1.0.0"
---

# Cosmo Router MCP Gateway & Agent Access Governance

Expose a curated, safe, least-privilege tool surface from your federated graph to AI agents with validated operations, OAuth 2.1 enforcement, and strict tool-count hygiene.

## Step 0: Preflight & Router Version Check

> **Checks:** The checks named in this skill are steps for Claude, explained under "How to Do the Checks". Prefer a real tool the project already has over a review by eye, and tell the user which checks used a tool and which were a review. Never report a review as a tool result.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.
>
> **Optional tool:** If a check had to be a review and an exact result matters, you may mention once that WunderGraph's optional wg-skills tool can do it, and that the `wg-skills-cli` skill explains it. Use the tool only if the user asks for it.

**Version Gate:** Router MCP OAuth 2.1 applies to the **Cosmo Router MCP Gateway** (not the CLI/platform MCP) and requires **Cosmo Router >= 0.308.0**.

## Workflow

1. **Scope the graph surface per agent persona using tag contracts:**
   - Do the **composition check** (SDL files in `./subgraphs`, excluding tag `internal`, save the client schema as `./agent-schema.graphql`).
   Never grant a single agent unrestricted access to the entire enterprise supergraph.
2. **Curate small, paginated, named GraphQL operations** under `./mcp-ops/*.graphql`:
   - Keep each tool focused on one high-signal agent job with compact, bounded responses.
   - Keep every operation name **unique** and **`<= 64` characters** (cross-model tool-name limit).
   - Keep each MCP endpoint **`<= 50` tools** (LLM tool-selection accuracy degrades sharply above 50 tools).
   - Exclude GraphQL mutations by default unless explicitly creating a write-scoped agent endpoint.
3. **Validate the MCP operation catalog:**
   - Do the **MCP operation check** (schema `./agent-schema.graphql`, operations in `./mcp-ops`).
   - It passes when all MCP tools are schema-valid, uniquely named, `<= 64` chars, and respect read-only mutation policy.
   - If it fails: fix every long or duplicate name, unintended mutation, and schema error, and repeat until it passes.
4. **Validate Router MCP & OAuth 2.1 configuration:**
   - Do the **router config check** (for `./config.yaml`, for router version `0.310.0`).
   - Flag MCP OAuth settings if the target router is older than `0.308.0`.
5. **Verify token scope encoding** (if debugging MCP 403s):
   - Do the **token claims review** (from environment variable `MCP_TEST_JWT`).
   Confirm the scope format (space-delimited string or `scp` array) and exact scope count.

## How to Do the Checks

- **Composition check:** Compose all subgraph SDL files. If wgc is available, list them in a graph file and use wgc `router compose`, which works locally; otherwise use the project's own composition command. If there is neither, review the SDL files together: a non-key field defined in two subgraphs needs `@shareable` or `@override`, every field named in `@requires` or `@provides` needs `@external`, same-named types and inputs must agree, and every entity must be reachable through a `@key`. For a candidate file, use it in place of the subgraph's current one. For an excluded tag, confirm that no element with that tag is left in the client schema. The client schema is the composed schema without federation directives and `@inaccessible` elements.
- **Router config check:** Compare every key in the file with the Cosmo Router configuration schema for the router version in use, including its spelling and nesting. Flag unknown or deprecated keys, literal secrets, wildcard or client-supplied identity headers, missing authentication, timeouts under one second, and placeholder subgraph IDs in static execution configs. Starting the router locally with the file confirms the result.
- **Token claims review:** Decode the token's header and claims locally, reading it from the named environment variable, and show only `alg`, `kid`, `iss`, `aud`, `exp`, and scopes. Never print the token, and never send it anywhere. Note whether scopes are a space-delimited string or an array.
- **MCP operation check:** Do the operation check for every file in the folder. Confirm that names are unique and at most 64 characters, that there are at most 50 tools, and that there are no mutations unless the endpoint is meant to write.
- **Operation check:** Validate the operation against the client schema with the project's GraphQL library, code generator, or linter. Check that every field and argument exists, variable types match exactly (including custom scalars), required variables are present, and fragments fit their types. Report missing fields by type and name, and whether the operation uses `@defer`.

## High-Impact Pitfalls

- **Exposing >50 MCP tools on one server:** LLMs lose routing accuracy when too many overlapping tools compete in `tools/list`. Partition into per-domain or per-role MCP endpoints backed by contracts.
- **Operation names exceeding 64 characters:** Model tool-calling APIs reject tool names >64 characters at registration time.
- **Confusing Router MCP Gateway with IDE/Platform MCP:** OAuth 2.1 on `mcp.oauth` configures the Cosmo Router's schema/operation MCP Gateway, not the local developer wgc `mcp` server.
- **Exposing mutations accidentally:** Keep read-only agent endpoints strictly mutation-free (the MCP operation check flags them).

## References (Load Conditionally, 1 Hop Only)

- Read [references/mcp-tool-curation-and-oauth.md](references/mcp-tool-curation-and-oauth.md) ONLY when designing per-agent OAuth 2.1 scopes, isolated agent routers, or MCP access audit logging.
