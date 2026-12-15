# AGENTS.md — Contributor & Agent Contract for `wundergraph/skills`

This repository houses the standalone Go companion CLI (`wg-skills`, built on `graphql-go-tools/v2`) and the cross-agent Skills catalog (`skills/`) for building and consuming GraphQL APIs with WunderGraph Cosmo & Hub.

## Canonical Commands (Run Before Finishing Any Change)

```bash
go build -o bin/wg-skills ./cli/cmd/wg-skills   # Build CLI binary
go test ./...                                   # Unit + black-box CLI contract tests
node tooling/lint-skills.mjs                    # Spec, budgets, 1-hop links, CLI-flag drift check
node tooling/check-confidentiality.mjs          # Zero-leak check across all public artifacts
node tooling/generate-manifests.mjs --check     # Verify multi-harness manifest & SHA-256 parity
node evals/runners/run-evals.mjs --help         # Multi-harness trigger & A/B trajectory evals
```

## Non-Negotiable Architectural Invariants

1. **CLI owns determinism; skills own judgment.** Put parsing, validation, composition, planning, diffing, and codegen in `cli/`. Never simulate parsers or duplicate flag manuals in Markdown.
2. **`stdout` is a versioned machine API.** Under `--json` (or non-TTY mode), `stdout` emits one valid JSON object (or NDJSON stream) on success and is **strictly empty** on failure; structured error JSON and human notices go only to `stderr`.
3. **Zero interactive hangs.** Never prompt on `stdin`, launch browsers, or invoke pagers when `!isatty`, `CI=true`, `--non-interactive`, or an AI agent is detected. Missing required args fail immediately with exit code `2`.
4. **Fixed semantic exit codes (`0–6`).** `0` OK, `1` internal, `2` usage/bad input, `3` domain validation findings, `4` auth/permission, `5` not-found/conflict/stale, `6` transient network.
5. **Every error teaches the next turn.** Emit `code`, `message`, `retryable`, structured `diagnostics[]`, `hint`, and `suggestedCommand` — never interpolate secrets into outputs or suggestions.
6. **Self-describing offline binary.** `--help`, `commands --json`, `schema <cmd> --json`, `explain <code>`, and `skills get <topic>` come from one registry and run offline in `< 20ms`.
7. **Safe mutations & bounded outputs.** All mutating commands support `--dry-run --json`. Collection/diagnostic commands bound defaults via `--limit`, `--fields`, and `--out <path>`.
8. **Sandbox & input hardening.** Reject unknown flags strictly, canonicalize paths inside `--cwd`, reject control chars, survive read-only `$HOME` via `$TMPDIR`, and keep local engines 100% offline.
9. **Strict `agentskills.io` portability.** Canonical `skills/<name>/SKILL.md` uses spec-only frontmatter (`name`, `description`, `license`, `compatibility`, flat string `metadata`). Descriptions stay `120–500` chars with third-person trigger words + explicit negative boundaries (`Do not use...`). `SKILL.md` targets `≤ 300` lines (`500` hard cap); `references/` strictly 1 hop deep (TOC if `> 100` lines).
10. **Zero Experience Rot.** Every CLI invocation in `skills/**` is validated against `wg-skills commands --json` by `tooling/lint-skills.mjs`.
11. **Zero confidentiality leaks.** Never put customer names, internal ticket/call IDs, or private org details in `skills/`, `cli/`, `contracts/`, `evals/`, `fixtures/`, `packaging/`, `README.md`, or manifests.
12. **Eval-driven shipping.** Every skill change must pass static lint, suite-wide trigger evals (`Precision ≥ 0.95`, `Recall ≥ 0.90`), and paired baseline vs. skill trajectory evals across Claude, Codex, and Antigravity.

## Definition of Done

- **CLI change:** Registered in single command registry, JSON schemas updated in `contracts/v1/`, black-box non-TTY contract tests pass (`go test ./...`), and `tooling/lint-skills.mjs` passes.
- **Skill change:** Passes `tooling/lint-skills.mjs`, `tooling/check-confidentiality.mjs`, `tooling/generate-manifests.mjs --check`, and shows positive lift or zero regression in `evals/`.

## Releasing

For a stable release, run `npm run release:bump -- <X.Y.Z>`, commit all regenerated files and merge the PR to `main`. [release.yml](.github/workflows/release.yml) checks `release-meta.json` and skips versions already tagged. Only `publish-npm` gets `id-token: write`. It publishes the tested tarballs with provenance through GitHub Actions OIDC in the `release` environment. Never add an npm credential or token fallback to CI.

### One-time rollout for the repository owner

- [ ] **Dry run.** Dispatch `release.yml` on the workflow PR branch with `dry_run: true` (the default is a real release). Confirm `release` and `verify-npm-artifact` pass and `publish-npm` is skipped. Download and inspect `npm-tarballs` for eight 1.0.1 tarballs and `SHA256SUMS`. Check the extracted directory with `node scripts/npm-verify-tarballs.mjs npm-tarballs 1.0.1`.
- [ ] **Restrict deployments.** Create the GitHub environment `release` in `wundergraph/skills` and allow deployments only from the `main` branch. Merge the workflow PR at the already tagged 1.0.1. Hold other version bumps until rollout is complete.
- [ ] **Create package records.** On your laptop, use npm ≥ 11.15 with 2FA and publish rights on `@wundergraph`. Run `npm stage publish ./<file>.tgz --access public` for each downloaded tarball. Confirm each package's settings page opens. Never approve the staged 1.0.1 versions. npm shows its own `0.0.0-stage` placeholder. Staging reserves a version, so keep 1.0.2 free. Prepare the bump PR with `npm run release:bump -- 1.0.2`, commit all regenerated files and get it ready to merge.
- [ ] **Configure trusted publishers and merge within 48 hours.** For each package in [the inventory](packaging/npm/packages.mjs), run `npm trust github <pkg> --file release.yml --repo wundergraph/skills --env release --allow-publish` or enter those exact case-sensitive values on npmjs.com and allow direct publishing. Merge the bump PR. Recreate any publisher that expires after 48 hours without use.
- [ ] **Verify 1.0.2.** Confirm `publish-npm` published all eight packages. For each, check that `npm view <pkg>@1.0.2 dist.attestations.provenance --json` returns metadata and inspect the provenance statement for the bump PR's merge commit. Confirm `npm view @wundergraph/skills dist-tags.latest` returns `1.0.2`. In a fresh project, run `npm install @wundergraph/skills-cli@1.0.2` and confirm `npm audit signatures` passes.
- [ ] **Lock down all eight packages.** Select “Require two-factor authentication and disallow tokens” on each package and recheck the saved setting. Reject all eight staged 1.0.1 versions.

If staging cannot create a new package record, the owner can manually publish the real 1.0.1 tarball with 2FA. That version will lack provenance. Use trusted publishing from 1.0.2 onward.

### Recovering a partial npm release

The tag already exists and the GitHub Release, Homebrew and Scoop may already be public. Fix the npm settings, then **re-run only the failed `publish-npm` job of the original run**. A new dispatch or full rerun sees the tag, sets `should_release=false` and skips publishing. Never delete the tag.

The retry uses the original tarballs and skips an existing version only if its SHA-512 integrity matches and it has provenance. Stop and prepare a reviewed recovery release if an immutable version fails those checks, the workflow needs changes, GitHub's 30-day rerun window has closed or the artifact is unavailable (30-day retention).

### Adding an npm package

Add it to [the inventory](packaging/npm/packages.mjs) before its consumers and update generation and tests. Before the first release, dry-run the branch and stage the new tarball at a version you will never release. Confirm the settings page opens, configure the same trusted publisher within 48 hours of first use and verify provenance after release. Apply the same token restriction and reject the staged version.

## Deeper Scoped Guidance

- CLI machine contract & testing rules: `cli/AGENTS.md` and `contracts/v1/`
- Eval authoring & grading rules: `evals/AGENTS.md`
