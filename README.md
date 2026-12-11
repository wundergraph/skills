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

## Skill Catalog (13 MECE Skills)

| Wave | Skill | Scope |
| :-: | :--- | :--- |
| **1** | `graphql-schema-and-federation` | Offline GraphQL schema design, Federation v2 composition pre-checks & error diagnosis, monolith splits, heuristic query-plan diffs |
| **1** | `graphql-client-and-context` | Bounded supergraph search & BFS schema slicing, client operation & variable validation, codegen, `@defer` |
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
- Semantic exit codes (`0` OK, `1` internal, `2` usage, `3` validation findings, `4` auth, `5` conflict, `6` transient)
- Stateless, ID-less opt-out telemetry (`DO_NOT_TRACK=1`, `DISABLE_TELEMETRY=1`, `WG_TELEMETRY_DISABLED=1`, `WG_OFFLINE=1`, `WG_TELEMETRY=log`).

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
