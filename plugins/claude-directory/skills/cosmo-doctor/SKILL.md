---
name: cosmo-doctor
description: >-
  Diagnose failing, hanging, or 401/403 CLI commands, verify SSO/OIDC/RBAC/API
  key permissions and org context, automatically bisect large failing GraphQL
  queries into minimal reproductions, and assemble secret-redacted support
  bundles. Edits no project files and writes only the support bundle. Use when troubleshooting CLI errors, auth/WAF
  blocks, protobuf decode mismatches, or suspected product bugs. Do not use to
  edit schemas (use graphql-schema-and-federation) or change CI pipelines (use
  cosmo-schema-ci).
license: Apache-2.0
compatibility: >-
  Works 100% offline with wg-skills >= 1.0.0; diagnostics edit no project files;
  writes only a redacted support bundle.
metadata:
  author: wundergraph
  version: "1.0.0"
  min-cli-version: "1.0.0"
---

# Cosmo Doctor: Read-Only Triage, Query Bisection & Redacted Bundles

Isolate local, sandbox, auth/WAF, version-skew, and product-bug root causes without mutating the repository, bisect huge failing queries automatically, and assemble clean redacted support bundles.

## Step 0: Strictly Read-Only Rule & Environment Probe

Never edit user schemas, router configs, or CI files during diagnosis unless the user explicitly asks to switch to a repair workflow. Start with:

- Run wg-skills `doctor`.
- Run wg-skills `auth status`.

> **Using wg-skills:** The wg-skills checks named in this skill belong to WunderGraph's optional, separately obtained command-line tool (1.0.0 or later). Use it only if it is already available and the user agrees: before the first check in a conversation, say that it is a local WunderGraph tool and what it will check, and ask. Do not obtain or update it yourself. Run each check with the inputs listed, ask for JSON output, and set the environment variable WG_OFFLINE to 1 on every run so that the tool sends and downloads nothing. Use its built-in command reference only to look up syntax. If it is not available or the user declines, continue with the guidance here and tell the user which checks did not run.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.

## Decision Tree

| Symptom | Diagnostic Command | Reference |
| :--- | :--- | :--- |
| CLI fails, hangs, or hits `EPERM` in container/sandbox | wg-skills `doctor` (check `homeWritable`, `tmpWritable`, `offlineMode`) | `references/wgc-failure-triage.md` |
| 401 / 403 / JWT scope failure | wg-skills `auth status` & wg-skills `auth test-token` (token-env `<ENV>`) | `references/wgc-failure-triage.md` |
| Large production query fails or differs across routers | wg-skills `query bisect` (operation `<huge.graphql>`, schema `<sdl>`) | `references/query-bisection-and-bundles.md` |
| Two router responses diverge | wg-skills `diff responses` (left `<a.json>`, right `<b.json>`) | `references/query-bisection-and-bundles.md` |
| Suspected product bug or missing feature | wg-skills `bundle create` (include `<files>`, redact, out `./support-bundle.json`) | `references/query-bisection-and-bundles.md` |

## Workflow

1. **Collect environment & auth state:** Run `doctor` and `auth status`. Verify CLI version, `cwdWritable`, `homeWritable`, `offlineMode`, and credential env presence (never print raw token values).
2. **Isolate the failing layer:**
   - **Local/Container:** Read-only home directory or Node runtime mismatch -> use a writable temp directory / use the static wg-skills binary / pin CLI version.
   - **Network/WAF vs. RBAC 403:** Inspect JWT claims offline with wg-skills `auth test-token` (token-env `MY_JWT`) (never pass tokens on `argv`). Distinguish org/namespace RBAC denials from upstream WAF blocks.
   - **CLI vs. Control-Plane Version Skew:** Protobuf decode errors after a control-plane upgrade indicate a stale pinned CLI -> ask the user to update it.
3. **Minimize failing queries automatically** instead of hand-editing thousands of lines:
   - Run wg-skills `query bisect` (operation `./failing.graphql`, schema `./schema.graphql`).
4. **Escalate confirmed product bugs cleanly:** When evidence points to a product bug or unsupported feature, stop improvising fragile workarounds and build a redacted support bundle:
   - Run wg-skills `bundle create` (include `./config.yaml`, redact, out `./support-bundle.json`).
5. **Verification gate:** Confirm the output report identifies (a) exact failing layer, (b) minimal reproducible evidence, (c) zero leaked secrets/tokens, and (d) exact next action or skill handoff.

## High-Impact Pitfalls

- **Passing secrets on `argv`:** Never pass a raw token as an argument — tokens leak into shell history and agent transcripts. Use token-env `<ENV_VAR>` or `token-stdin`.
- **Sharing raw configs in support tickets:** Route configs through wg-skills `bundle create` (redact) (which structurally scrubs YAML/JSON secrets, URL credentials, PEM blocks, Bearer tokens, JWTs, and emails and warns on any skipped files), then inspect the bundle once before sharing externally.
- **Improvising workarounds for confirmed product bugs:** Report the exact version, minimal query, and redacted bundle instead of hacking around platform limits.

## References (Load Conditionally, 1 Hop Only)

- Read [references/wgc-failure-triage.md](references/wgc-failure-triage.md) ONLY when triaging 403/WAF blocks, read-only container failures, or protobuf decode mismatches.
- Read [references/query-bisection-and-bundles.md](references/query-bisection-and-bundles.md) ONLY when bisecting large failing GraphQL operations or assembling support bundles.
