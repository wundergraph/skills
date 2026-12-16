# WunderGraph Skills & `wg-skills` CLI

[![skills.sh](https://skills.sh/b/wundergraph/skills)](https://skills.sh/wundergraph/skills)

Official Agent Skills catalog (`agentskills.io`) and standalone Go CLI (`wg-skills`, built on `graphql-go-tools/v2`) for building great GraphQL APIs, operating WunderGraph Cosmo & Hub, and consuming GraphQL cleanly on the client side with AI coding agents.

## Quick Install

Pick **one** install method per agent harness (avoid installing both a plugin and `npx skills` copies into the same harness to prevent duplicate skill listings):

- **Universal (`npx skills` — Claude Code, Codex, Grok Build, Antigravity, Copilot, OpenCode, etc.):**
  ```bash
  npx skills add wundergraph/skills
  ```
- **GitHub CLI (`gh` v2.90+):**
  ```bash
  gh skill install wundergraph/skills
  ```
- **Claude Code Marketplace:**
  ```bash
  claude plugin marketplace add wundergraph/skills
  claude plugin install wundergraph@wundergraph
  ```
  *(Enable auto-update for third-party marketplaces in `/plugin` → Marketplaces.)*
- **Zero-Drift JS/TS Projects (`package.json`):**
  ```bash
  npm install -D @wundergraph/skills-cli @wundergraph/skills
  npx skills sync -y
  ```
- **Standalone Go CLI Binary:**
  ```bash
  brew install wundergraph/tap/wg-skills
  # or build from source:
  CGO_ENABLED=0 go build -trimpath -o bin/wg-skills ./cli/cmd/wg-skills
  ./bin/wg-skills init
  ```

## Skill Catalog (16 MECE Skills)

| Wave | Skill | Scope |
| :-: | :--- | :--- |
| **1** | `graphql-schema-and-federation` | Offline GraphQL schema design, Federation v2 composition pre-checks & error diagnosis, monolith splits, heuristic query-plan diffs |
| **1** | `graphql-client-and-context` | Bounded supergraph search & BFS schema slicing, client operation & variable validation, codegen, `@defer` |
| **1** | `graphql-server-resolvers` | Resolver implementation in Apollo Server, Yoga, Pothos, NestJS, gqlgen, Strawberry, DGS, Hot Chocolate: context, auth, errors, subscriptions, uploads |
| **1** | `graphql-performance-and-dataloader` | N+1 diagnosis, request-scoped DataLoader batching, `__resolveReference` batching, projection, query-count regression tests |
| **1** | `graphql-testing` | In-process operation tests, federated `_entities` tests, MSW and schema-generated client mocks, auth and null-bubbling cases |
| **1** | `cosmo-quickstart` | Local federated dev, POCs, single-subgraph override composition, namespaces, deployment models |
| **1** | `cosmo-migrate-from-apollo` | Apollo/Hive migration scanner, Rover → `wgc` mapping, compatibility flags, PQ import, response parity diffs |
| **1** | `cosmo-schema-ci` | Pinned CI pipelines, breaking-change triage, safe overrides, staged rollouts, execution-config ID checks |
| **1** | `cosmo-connect` | OpenAPI → SDL, SDL → Protobuf v3 + `proto.lock` (with `reservedNumbers`), `dns:///` gRPC routing & compatibility checks |
| **1** | `cosmo-doctor` | Strictly read-only CLI/sandbox/auth triage, automated AST query bisection, secret-redacted support bundles |
| **2** | `cosmo-governance-and-hub` | Dream queries, schema proposals, Hub Git sync, Relay/deprecation linting, `@tag` contract pre-checks, safe deletion checks |
| **2** | `cosmo-mcp-and-agent-gateway` | Router MCP Gateway curation (`<=64`-char names, `<=50`-tool caps), OAuth 2.1, mutation blocking |
| **2** | `cosmo-router-security` | JWT/JWKS scope audits, spoof-proof header rules, persisted operation allowlists, demand control |
| **2** | `cosmo-router-ops` | Upstream-schema `config.yaml` validation, base/overlay rendering & drift diffs, OTel, caching, Go modules, upgrades |
| **3** | `cosmo-feature-flags` | Progressive subgraph delivery, mandatory base-publish checks, canary routing, stale-flag pruning |
| **3** | `cosmo-streams` | Cosmo Streams (EDFS) Kafka/NATS/Redis provider cross-checks & resilient subscription design |

## Agent-First CLI (`wg-skills`)

Built as a static Go binary (`CGO_ENABLED=0`) on `github.com/wundergraph/graphql-go-tools/v2` for `< 20ms` cold starts, 100% offline local validation, and strict machine contracts:
- `wg-skills commands --json` & `wg-skills schema <cmd> --json` — offline JSON Schema introspection
- `wg-skills explain <ERROR_CODE>` — structured remediation guides
- `wg-skills skills get --name <skill>` & `wg-skills skills sync` — zero version skew between binary and skills
- Automatic, SHA-256-verified background skill updates on usage — see [Automatic Skill Updates](#automatic-skill-updates) below
- Semantic exit codes (`0` OK, `1` internal, `2` usage, `3` validation findings, `4` auth, `5` conflict, `6` transient)
- Zero-PII, opt-out telemetry with Cosmo Cloud org-level PostHog group attribution (`cosmo_organization`) — see [Telemetry & Privacy](#telemetry--privacy) below.

## Automatic Skill Updates

When a user or AI agent runs any skill via `wg-skills` (or `scripts/wg.sh`), `wg-skills` keeps installed WunderGraph skills up to date automatically **without adding latency or breaking offline sandboxes**:

- **Zero hot-path latency:** Foreground CLI commands stay 100% offline (`< 20ms`). At most once every 6 hours (with ETag `304 Not Modified` caching), `wg-skills` spawns a detached background updater (`wg-skills skills update --remote --background`).
- **Cryptographically verified & atomic:** Fetches the published Agent Skills Discovery v0.2.0 `index.json` from GitHub Releases, verifies every skill `.tar.gz` archive's **SHA-256 digest** before extraction, rejects tar traversal/symlinks, and swaps files atomically while preserving harness symlinks (e.g., `.claude/skills -> .agents/skills`).
- **Safe boundaries:** Updates only installed WunderGraph skills (`author: wundergraph`) across standard workspace and user-global skill directories (`.agents/skills`, `.claude/skills`, `.cursor/skills`, `.codex/skills`, `.gemini/skills`). Never touches third-party skills, `node_modules/`, marketplace plugin caches, or locally edited skills (unless `--force` is passed). Automatically disabled in CI (`CI=true`) and network-disabled sandboxes.
- **Inspect, preview, or opt out:**
  ```bash
  wg-skills skills auto-update status --json        # show last check, latest remote version, installed locations
  wg-skills skills update --remote --dry-run --json # preview remote updates without modifying files
  wg-skills skills update --remote --json           # update all installed WunderGraph skills immediately
  wg-skills skills auto-update disable --json       # persistent opt-out (or set WG_NO_AUTO_UPDATE=1 / WG_OFFLINE=1)
  ```

## Telemetry & Privacy

`wg-skills` records lightweight, **zero-PII** usage events (`skills_cli_run`) to help measure which skills and commands save time across AI harnesses. Normal CLI commands never block on network I/O; events are spooled locally and flushed asynchronously in a detached background process with a 2-second timeout.

- **Collected fields (strict allowlist):** `skill` (16-skill allowlist from `WG_SKILL`), `cmd`, `agent`, `caller_type`, `interactive`, `ci`, `exit_code`, `err` (fixed error code), `dur_ms_bucket`, `os`, `arch`, `cli_version`, and — only when already authenticated against Cosmo Cloud (`https://cosmo-cp.wundergraph.com`) or explicitly configured via `COSMO_ORG_ID` — the opaque `cosmo_organization` ID (24h local cache; sent as PostHog group `cosmo_organization` with `distinct_id: "org:<id>"`).
- **Never collected:** emails, usernames, hostnames, machine IDs, IP/GeoIP (`$geoip_disable: true`), file paths, GraphQL SDL, operations, CLI arguments, raw error text, or self-hosted/air-gapped control-plane orgs.
- **Inspect or preview exact payloads:**
  ```bash
  wg-skills telemetry status --json
  wg-skills telemetry show --json
  wg-skills telemetry flush --dry-run --json   # inspect exact PostHog batch JSON without sending
  WG_TELEMETRY=log wg-skills doctor --json     # print events to stderr without spooling or sending
  ```
- **Opt out (any of these disables telemetry and clears local state):**
  ```bash
  wg-skills telemetry disable --json           # persistent opt-out + clears spool & cached orgId
  export DO_NOT_TRACK=1                        # or DISABLE_TELEMETRY=1 / WG_TELEMETRY_DISABLED=1 / WG_OFFLINE=1
  ```

## Multi-Harness Benchmark Summary

Evaluated across **10 deterministic GraphQL, Federation v2 (`@interfaceObject`, `@provides`, `@requires`, `@inaccessible`), Cosmo Router, Cosmo Connect (`proto.lock`, OpenAPI), MCP Gateway, and Schema CI tasks** (30 paired A/B comparisons / 60 runs, single run per cell, plus 117 Tier-1 routing trials) on **Claude Code**, **Codex CLI**, and **Antigravity (`agy`)** — full methodology, caveats, token accounting, and per-task results in [evals/reports/v1.0.0-benchmark.md](evals/reports/v1.0.0-benchmark.md):

| Harness | Tier-1 Routing (39 cases) | Baseline Pass | Treatment Pass | **Pass Lift** | **Wall-Time Speedup** | **Output Token Savings** | **Total Token / Cost Savings** |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: |
| **Claude Code** (`sonnet`) | 39/39 (100.0%) | 7/10 (70.0%) | **10/10 (100.0%)** | **+30.0 pp** | **1.65×** (-39.5%) | **-32.8%** | **-27.1% total tok** · **-15.2% USD** (**-40.7% $/pass**) |
| **Codex CLI** (`gpt-6.2-astra`) | 39/39 (100.0%) | 8/10 (80.0%) | **10/10 (100.0%)** | **+20.0 pp** | **1.25×** (-19.9%) | **-32.0%** | **-11.8% total tok** · **-24.0% uncached input** |
| **Antigravity** (`gemini-4-neon-high`) | 39/39 (100.0%) | 4/10 (40.0%) | **10/10 (100.0%)** | **+60.0 pp** | **2.32×*** (-56.9%) | **-44.3%*** | **-22.6% total tok*** (2 paired; 0 vs. 8 base timeouts) |
| **Aggregate (30 pairs / 60 runs)** | **117/117 (100.0%)** | **19/30 (63.3%)** | **30/30 (100.0%)** | **+36.7 pp** | **1.91×*** (-47.6%) | **-34.8%** | **-19.6% total tok** (2.49M saved across 22 paired completions) |

*\*Caveats: single run per cell (`n=1`); deterministic `verify.mjs` graders invoke `wg-skills` alongside direct file/AST/SHA-256 checks (self-grading for offline checks, not live Cosmo Cloud deployment); Tier-1 routing tests frontmatter selection from a skill list rather than implicit full-harness auto-activation; Antigravity baseline hit the 270s wall-clock cap on 8/10 tasks, which drives part of aggregate speedup and restricts Antigravity paired token math to the 2 non-timeout pairs (`t5`, `t7`). See [evals/reports/v1.0.0-benchmark.md](evals/reports/v1.0.0-benchmark.md) for full caveats.*

## License

Apache-2.0 — see [LICENSE](LICENSE).
