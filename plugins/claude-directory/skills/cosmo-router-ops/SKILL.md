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
metadata:
  author: wundergraph
  version: "1.0.0"
---

# Cosmo Router Operations: Config, Observability, Caching & Upgrades

Validate router configurations before deployment, eliminate Helm/environment drift, configure OTel exporters safely, tune caches, and execute low-risk router upgrades.

## Step 0: Before You Start

> **Checks:** The checks named in this skill are steps for Claude, explained under "How to Do the Checks". Prefer a real tool the project already has over a review by eye, and tell the user which checks used a tool and which were a review. Never report a review as a tool result.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.
>
> **Optional tool:** If a check had to be a review and an exact result matters, you may mention once that WunderGraph's optional wg-skills tool can do it, and that the `wg-skills-cli` skill explains it. Use the tool only if the user asks for it.

## Decision Tree

| Operational Task | Check | Load 1-Hop Reference Only If Needed |
| :--- | :--- | :--- |
| Validate `config.yaml` against target router version | **router config check** (for `./config.yaml`, for router version `<ver>`) | — |
| Render effective config (base + env overlay) | **effective config** (base `./base.yaml`, overlay `./prod.yaml`) | — |
| Diff staging vs. production router configs | **config comparison** (left `./staging.yaml`, right `./prod.yaml`) | — |
| Configure OTel tracing, metrics, dual exporters & alerts | **router config check** (for `./config.yaml`) | `references/observability-and-caching.md` |
| Configure Redis/Valkey entity caching & plan cache warmup | **router config check** (for `./config.yaml`) | `references/observability-and-caching.md` |
| Build custom Go router modules, pin builds, K8s/upgrades | **response comparison** (left `./v1-resp.json`, right `./v2-resp.json`) | `references/modules-upgrades-and-k8s.md` |

## Workflow

1. **Render effective config when overlays exist** (Helm values, environment overrides):
   - Do the **effective config** (base `./config.base.yaml`, overlay `./config.prod.yaml`).
2. **Validate the effective config against the exact target router version:**
   - Do the **router config check** (for `./config.yaml`, for router version `0.382.0`).
   - If it fails: fix unknown/deprecated keys (e.g., `websocket` not `websockets` or `web_socket`), hardcoded telemetry exporter secrets (use an environment-variable placeholder), and security warnings.
3. **Diff across environments** before promoting changes from staging to production:
   - Do the **config comparison** (left `./staging.yaml`, right `./prod.yaml`).
4. **Verify upgrades with response parity:** Replay critical operations against current vs. target router versions and assert zero regressions via the **response comparison** (left `./old.json`, right `./new.json`).
5. **Closed-loop verification gate:** Confirm the **router config check** finds no errors, and review every warning (especially placeholder subgraph IDs and timeouts under one second).

## How to Do the Checks

- **Router config check:** Compare every key in the file with the Cosmo Router configuration schema for the router version in use, including its spelling and nesting. Flag unknown or deprecated keys, literal secrets, wildcard or client-supplied identity headers, missing authentication, timeouts under one second, and placeholder subgraph IDs in static execution configs. Starting the router locally with the file confirms the result.
- **Effective config:** Merge the overlay over the base file key by key, and show the merged result with secrets left as placeholders.
- **Config comparison:** Compare the two files key by key after sorting the keys, and list added, removed, and changed settings without printing secret values.
- **Response comparison:** Compare the two JSON files by path, ignoring object key order but not list order. List every missing, extra, or changed value, including `errors`.

## High-Impact Pitfalls

- **Hardcoded secrets in telemetry exporter headers:** Always use environment-variable placeholders in `telemetry.tracing.exporters[].headers` — never literal keys.
- **Custom module outbound HTTP calls missing trace linkage:** Default Go `http.Client` does not auto-propagate W3C trace context; start child spans from `ctx.Request().Context()` and inject trace headers (or reuse the router-plugin instrumented HTTP client).
- **Custom module error headers hooked in middleware instead of `RouterOnRequest`:** Planning and validation errors bypass middleware; hook response-header logic at `RouterOnRequest` (or prefer native router header expressions).
- **Unpinned Go/OTel dependencies in custom router builds:** Always align `go.mod` dependency pins with the target Cosmo Router release to avoid build/runtime drift.

## References (Load Conditionally, 1 Hop Only)

- Read [references/observability-and-caching.md](references/observability-and-caching.md) ONLY when configuring dual OTel exporters, Datadog/New Relic/Dynatrace metrics, Redis/Valkey caching, or plan-cache warmers.
- Read [references/modules-upgrades-and-k8s.md](references/modules-upgrades-and-k8s.md) ONLY when building custom Go router modules, retiring forks, tuning K8s probes/HPA, or upgrading self-hosted deployments.
