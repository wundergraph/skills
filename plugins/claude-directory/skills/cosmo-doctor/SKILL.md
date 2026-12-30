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
metadata:
  author: wundergraph
  version: "1.0.0"
---

# Cosmo Doctor: Read-Only Triage, Query Bisection & Redacted Bundles

Isolate local, sandbox, auth/WAF, version-skew, and product-bug root causes without mutating the repository, bisect huge failing queries automatically, and assemble clean redacted support bundles.

## Step 0: Strictly Read-Only Rule & Environment Probe

Never edit user schemas, router configs, or CI files during diagnosis unless the user explicitly asks to switch to a repair workflow. Start with:

- Do the **environment check**.
- Do the **access review**.

> **Checks:** The checks named in this skill are steps for Claude, explained under "How to Do the Checks". Prefer a real tool the project already has over a review by eye, and tell the user which checks used a tool and which were a review. Never report a review as a tool result.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.
>
> **Optional tool:** If a check had to be a review and an exact result matters, you may mention once that WunderGraph's optional wg-skills tool can do it, and that the `wg-skills-cli` skill explains it. Use the tool only if the user asks for it.

## Decision Tree

| Symptom | Check | Reference |
| :--- | :--- | :--- |
| CLI fails, hangs, or hits `EPERM` in container/sandbox | **environment check**  | `references/wgc-failure-triage.md` |
| 401 / 403 / JWT scope failure | **access review** & **token claims review** (from environment variable `<ENV>`) | `references/wgc-failure-triage.md` |
| Large production query fails or differs across routers | **query reduction** (operation `<huge.graphql>`, schema `<sdl>`) | `references/query-bisection-and-bundles.md` |
| Two router responses diverge | **response comparison** (left `<a.json>`, right `<b.json>`) | `references/query-bisection-and-bundles.md` |
| Suspected product bug or missing feature | **redacted support bundle** (include `<files>`, with secrets replaced, save as `./support-bundle.json`) | `references/query-bisection-and-bundles.md` |

## Workflow

1. **Collect environment & auth state:** Do the environment check and the access review. Verify the CLI version, writable folders, network access, and which credential variables are set (never print raw token values).
2. **Isolate the failing layer:**
   - **Local/Container:** Read-only home directory or Node runtime mismatch -> use a writable temp directory / pin the CLI version.
   - **Network/WAF vs. RBAC 403:** Inspect JWT claims locally with the **token claims review** (from environment variable `MY_JWT`) (never pass tokens on `argv`). Distinguish org/namespace RBAC denials from upstream WAF blocks.
   - **CLI vs. Control-Plane Version Skew:** Protobuf decode errors after a control-plane upgrade indicate a stale pinned CLI -> ask the user to update it.
3. **Minimize failing queries automatically** instead of hand-editing thousands of lines:
   - Do the **query reduction** (operation `./failing.graphql`, schema `./schema.graphql`).
4. **Escalate confirmed product bugs cleanly:** When evidence points to a product bug or unsupported feature, stop improvising fragile workarounds and build a redacted support bundle:
   - Do the **redacted support bundle** (include `./config.yaml`, with secrets replaced, save as `./support-bundle.json`).
5. **Verification gate:** Confirm the output report identifies (a) exact failing layer, (b) minimal reproducible evidence, (c) zero leaked secrets/tokens, and (d) exact next action or skill handoff.

## How to Do the Checks

- **Response comparison:** Compare the two JSON files by path, ignoring object key order but not list order. List every missing, extra, or changed value, including `errors`.
- **Query reduction:** Remove half of the failing operation's selections, run it again, and keep the half that still fails. Repeat until removing any field makes the failure disappear. Run only queries, never mutations, against a non-production endpoint.
- **Redacted support bundle:** Copy the listed files into one new local file. Replace every token, key, password, certificate, URL credential, and email address with a placeholder, and have the user inspect it. Never send it anywhere.
- **Access review:** Confirm with the user which organization, namespace, and role the failing command uses. Check only whether the expected credential variables are set; never print their values.
- **Token claims review:** Decode the token's header and claims locally, reading it from the named environment variable, and show only `alg`, `kid`, `iss`, `aud`, `exp`, and scopes. Never print the token, and never send it anywhere. Note whether scopes are a space-delimited string or an array.
- **Environment check:** Check the version of the CLI that fails, and whether the working, home, and temp directories are writable and the network is reachable.

## High-Impact Pitfalls

- **Passing secrets on `argv`:** Never pass a raw token as an argument — tokens leak into shell history and agent transcripts. Read it from an environment variable.
- **Sharing raw configs in support tickets:** Put configs in a redacted support bundle, then have the user inspect the bundle before sharing it.
- **Improvising workarounds for confirmed product bugs:** Report the exact version, minimal query, and redacted bundle instead of hacking around platform limits.

## References (Load Conditionally, 1 Hop Only)

- Read [references/wgc-failure-triage.md](references/wgc-failure-triage.md) ONLY when triaging 403/WAF blocks, read-only container failures, or protobuf decode mismatches.
- Read [references/query-bisection-and-bundles.md](references/query-bisection-and-bundles.md) ONLY when bisecting large failing GraphQL operations or assembling support bundles.
