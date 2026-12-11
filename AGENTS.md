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

## Deeper Scoped Guidance

- CLI machine contract & testing rules: `cli/AGENTS.md` and `contracts/v1/`
- Eval authoring & grading rules: `evals/AGENTS.md`
