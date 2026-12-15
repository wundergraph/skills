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

For a stable release, run `npm run release:bump -- <X.Y.Z>`, commit all regenerated files and merge the PR to `main`. [release.yml](.github/workflows/release.yml) releases any version that is not tagged yet. The `release` job publishes the eight npm packages with npm trusted publishing: it has `id-token: write`, and npm exchanges the job's GitHub OIDC token for publish rights and adds provenance. There is no npm token, so a missing or failed publish fails the release. Never add an npm token to CI.

The job tags, builds, publishes to npm, and only then runs GoReleaser to publish the GitHub Release, Homebrew and Scoop. The npm step publishes only the versions the registry is missing, in three attempts at most. If it still fails, the tag and any packages published before the failure are public, and the GitHub Release has not run yet. Fix the cause (usually the trusted publisher settings) and re-run only the failed `release` job: it publishes the missing packages, then the GitHub Release, Homebrew and Scoop. A new run would see the tag and release nothing. If GoReleaser's publishing fails after npm succeeded, delete the incomplete GitHub Release (never the tag) and re-run only the failed job.

The trusted publisher trusts `release.yml` on every branch. The workflow refuses real releases off `main`, but anyone who can push a branch can change that check.

### One-time setup for the repository owner

1. Merge the PR that adds trusted publishing. It keeps version 1.0.1, which is already tagged, so nothing is released.
2. Create the eight packages by publishing 1.0.1 by hand from the v1.0.1 GitHub Release binaries. Log in to npm with 2FA and publish rights on `@wundergraph`, then paste this into a terminal. It stops at the first error, before anything is published if a binary is missing, and skips packages already on npm, so you can paste it again after fixing an error:

   ```bash
   (
     set -euo pipefail
     tmp="$(mktemp -d)"
     git clone --quiet --depth 1 --branch v1.0.1 https://github.com/wundergraph/skills.git "$tmp/repo"
     gh release download v1.0.1 --repo wundergraph/skills -D "$tmp/archives" -p 'wg-skills_1.0.1_*.tar.gz' -p 'wg-skills_1.0.1_*.zip'
     cd "$tmp/repo"
     for f in "$tmp"/archives/*; do
       d="dist/$(basename "$f" | sed -E 's/^wg-skills_1\.0\.1_//; s/\.(tar\.gz|zip)$//')"
       mkdir -p "$d"
       case "$f" in *.zip) unzip -q "$f" -d "$d" ;; *) tar -xzf "$f" -C "$d" ;; esac
     done
     node packaging/npm/generate-npm-packages.mjs --binaries-dir dist --require-binaries
     for d in packaging/npm/dist/{darwin-arm64,darwin-x64,linux-x64,linux-arm64,win32-x64,win32-arm64,cli} .; do
       name="$(node -p "require('./$d/package.json').name")"
       if [ "$(npm view "$name@1.0.1" version 2>/dev/null || true)" = 1.0.1 ]; then echo "already on npm: $name"; continue; fi
       (cd "$d" && npm publish --access public)
     done
   )
   ```

3. On npmjs.com, add a trusted publisher to each of the eight packages: GitHub Actions, organization `wundergraph`, repository `skills`, workflow `release.yml`, no environment, and allow direct publishing (`npm publish`) under the allowed actions. Then release 1.0.2 (`npm run release:bump -- 1.0.2`) within 48 hours, since a trusted publisher that has never published expires.
4. After 1.0.2 is on npm, set "Require two-factor authentication and disallow tokens" on each of the eight packages. Trusted publishing keeps working.

To add an npm package, add it to `packaging/npm/generate-npm-packages.mjs` and to the publish step in `release.yml`, publish its first version by hand, and add the same trusted publisher with direct publishing allowed.

## Deeper Scoped Guidance

- CLI machine contract & testing rules: `cli/AGENTS.md` and `contracts/v1/`
- Eval authoring & grading rules: `evals/AGENTS.md`
