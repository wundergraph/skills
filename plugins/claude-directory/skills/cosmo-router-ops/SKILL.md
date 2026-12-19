---
name: cosmo-router-ops
description: >-
  Configure, validate, and operate WunderGraph Cosmo Router in production:
  version-aware config.yaml validation, base/overlay effective config rendering
  and environment drift diffing, OpenTelemetry tracing/metrics/alerts,
  entity/response and plan cache warmup, custom Go modules, upgrades, and
  Kubernetes/self-hosted ops. Use when tuning or upgrading Cosmo Router. Do not
  use for JWT/CORS/persisted-op security (use cosmo-router-security) or
  read-only CLI triage (use cosmo-doctor).
license: Apache-2.0
compatibility: >-
  Works 100% offline with wg-skills >= 1.0.0 for version-aware router config
  validation, rendering, and environment diffing.
metadata:
  author: wundergraph
  version: "1.0.0"
  min-cli-version: "1.0.0"
---

# Cosmo Router Operations: Config, Observability, Caching & Upgrades

Validate router configurations deterministically before deployment, eliminate Helm/environment drift, configure OTel exporters safely, tune caches, and execute low-risk router upgrades.

## Step 0: Preflight Check

- Run wg-skills `version`.

> **Using wg-skills:** The wg-skills checks named in this skill belong to WunderGraph's optional, separately obtained command-line tool (1.0.0 or later). Use it only if it is already available and the user agrees: before the first check in a conversation, say that it is a local WunderGraph tool and what it will check, and ask. Do not obtain or update it yourself. Run each check with the inputs listed, ask for JSON output, and set the environment variable WG_OFFLINE to 1 on every run so that the tool sends and downloads nothing. Use its built-in command reference only to look up syntax. If it is not available or the user declines, continue with the guidance here and tell the user which checks did not run.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.

## Decision Tree

| Operational Task | Primary Command | Load 1-Hop Reference Only If Needed |
| :--- | :--- | :--- |
| Validate `config.yaml` against target router version | wg-skills `router config validate` (file `./config.yaml`, router-version `<ver>`) | — |
| Render effective config (base + env overlay) | wg-skills `router config render` (base `./base.yaml`, overlay `./prod.yaml`) | — |
| Diff staging vs. production router configs | wg-skills `router config diff` (left `./staging.yaml`, right `./prod.yaml`) | — |
| Configure OTel tracing, metrics, dual exporters & alerts | wg-skills `router config validate` (file `./config.yaml`) | `references/observability-and-caching.md` |
| Configure Redis/Valkey entity caching & plan cache warmup | wg-skills `router config validate` (file `./config.yaml`) | `references/observability-and-caching.md` |
| Build custom Go router modules, pin builds, K8s/upgrades | wg-skills `diff responses` (left `./v1-resp.json`, right `./v2-resp.json`) | `references/modules-upgrades-and-k8s.md` |

## Workflow

1. **Render effective config when overlays exist** (Helm values, environment overrides):
   - Run wg-skills `router config render` (base `./config.base.yaml`, overlay `./config.prod.yaml`).
2. **Validate the effective config against the exact target router version:**
   - Run wg-skills `router config validate` (file `./config.yaml`, router-version `0.382.0`).
   - Exit `3` (`ROUTER_CONFIG_INVALID`): fix unknown/deprecated keys (e.g., `websocket` not `websockets` or `web_socket`), hardcoded telemetry exporter secrets (use an environment-variable placeholder), and security warnings.
3. **Diff across environments** before promoting changes from staging to production:
   - Run wg-skills `router config diff` (left `./staging.yaml`, right `./prod.yaml`).
4. **Verify upgrades with response parity:** Replay critical operations against current vs. target router versions and assert zero regressions via wg-skills `diff responses` (left `./old.json`, right `./new.json`).
5. **Closed-loop verification gate:** Confirm `router config validate` exits `0` with zero errors and all warnings reviewed (especially `ROUTER_DUMMY_SUBGRAPH_IDS` and `ROUTER_SUBSECOND_TIMEOUT_WARNING`).

## High-Impact Pitfalls

- **Hardcoded secrets in telemetry exporter headers:** Always use environment-variable placeholders in `telemetry.tracing.exporters[].headers` — never literal keys.
- **Custom module outbound HTTP calls missing trace linkage:** Default Go `http.Client` does not auto-propagate W3C trace context; start child spans from `ctx.Request().Context()` and inject trace headers (or reuse the router-plugin instrumented HTTP client).
- **Custom module error headers hooked in middleware instead of `RouterOnRequest`:** Planning and validation errors bypass middleware; hook response-header logic at `RouterOnRequest` (or prefer native router header expressions).
- **Unpinned Go/OTel dependencies in custom router builds:** Always align `go.mod` dependency pins with the target Cosmo Router release to avoid build/runtime drift.

## References (Load Conditionally, 1 Hop Only)

- Read [references/observability-and-caching.md](references/observability-and-caching.md) ONLY when configuring dual OTel exporters, Datadog/New Relic/Dynatrace metrics, Redis/Valkey caching, or plan-cache warmers.
- Read [references/modules-upgrades-and-k8s.md](references/modules-upgrades-and-k8s.md) ONLY when building custom Go router modules, retiring forks, tuning K8s probes/HPA, or upgrading self-hosted deployments.
