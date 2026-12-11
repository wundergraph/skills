# Evaluation Harness Rules (`evals/AGENTS.md`)

1. **Eval-First Authoring:** Before adding or editing a skill, define the user prompt, isolated fixture, and deterministic verifier.
2. **Separate Discovery From Execution:**
   - **Trigger Evals (`evals/triggers/suite.json`):** Evaluate Turn-0 routing across the entire 13-skill catalog simultaneously (positives, hard negatives, sibling confusers). Target: `Precision >= 0.95`, `Recall >= 0.90`.
   - **Paired Trajectory Evals (`evals/trajectories/`):** Run clean-sandbox A/B trials comparing **(A) Baseline (no skills, no CLI skill guidance)** vs. **(B) Full skill pack + `wg-skills` CLI** across `claude`, `codex`, and `agy`.
3. **Deterministic Grading Only:** Verify final workspace state (valid composed SDL, query validation exit `0`, exact config flags present, redacted bundle with zero secret leaks, minimal bisected query) with executable assertions — never rely on self-reported agent summaries.
4. **Sanitized Fixtures Only:** Every fixture, prompt, schema, and report must use generic synthetic domain names (e.g., `acme`, `shop`, `catalog`, `orders`, `accounts`). Zero customer names or internal IDs.
5. **Report Per Harness:** Record exact harness version, model, pass rate (A vs. B), trigger accuracy, wall time, and token/turn stats in `evals/reports/`. Never hide per-harness regressions behind cross-model averages.
