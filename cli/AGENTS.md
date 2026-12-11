# CLI Contributor Rules (`cli/AGENTS.md`)

1. **Single Command Registry (`cli/internal/registry/`):** Every subcommand declares its name, summary, flags (with types/defaults/required), side-effect class (`read-only`, `mutating`, `destructive`), exit codes, and JSON Schemas once. `--help`, `commands --json`, and `schema <cmd> --json` render exclusively from this registry.
2. **Central Responder (`cli/internal/output/`):** Handlers return `(data any, err error)` — never call `fmt.Println` directly inside command logic.
   - Success (`--json`): write `{ "ok": true, "schemaVersion": 1, "data": ..., "meta": ... }` to `stdout`, exit `0`.
   - Failure (`--json`): write **0 bytes** to `stdout`; write `{ "ok": false, "schemaVersion": 1, "error": { "code", "message", "retryable", "diagnostics", "hint", "suggestedCommand", "docs" } }` to `stderr`, exit with semantic code (`1–6`).
3. **Exit Code Contract:**
   - `0` OK (including clean `--dry-run` and passing validation)
   - `1` `ERR_INTERNAL`
   - `2` `ERR_USAGE` (unknown flag, missing arg/confirmation, invalid JSON input, traversal/control char)
   - `3` `ERR_VALIDATION` (command succeeded in auditing and found schema/composition/config/security violations)
   - `4` `ERR_AUTH`
   - `5` `ERR_CONFLICT` (not found, already exists, stale precondition)
   - `6` `ERR_TRANSIENT` (network/timeout/rate-limit)
4. **Hardening & Sandbox Rules:**
   - Reject unknown flags strictly (populate `didYouMean` in error details).
   - Canonicalize user paths under `--cwd`; reject `..` traversal unless explicitly allowed.
   - Reject null bytes / ASCII control characters (`< 0x20` except `\t`, `\n`, `\r`) and `?`/`#`/`%` in resource IDs.
   - Redact bearer tokens, API keys, and credentials before any log, error, or bundle write.
   - Never crash when `$HOME` is read-only or network is disabled; fall back to `$TMPDIR` or in-memory state.
5. **Telemetry:** Stateless, ID-less, opt-out (`DO_NOT_TRACK=1`, `DISABLE_TELEMETRY=1`, `WG_TELEMETRY_DISABLED=1`, `WG_OFFLINE=1`). Print payload to `stderr` without sending when `WG_TELEMETRY=log`. Spool locally during agent runs so sandboxed agents never see outbound network prompts.
6. **Contract Tests (`cli/tests/contract/`):** Every new command must have a subprocess test with closed `stdin`, `NO_COLOR=1`, `CI=1`, and JSON Schema validation.
