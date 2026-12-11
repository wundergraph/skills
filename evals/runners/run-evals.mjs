#!/usr/bin/env node
/**
 * Unified multi-harness eval runner for wundergraph/skills.
 *
 * Dispatches:
 *   - Suite-wide trigger & collision evals (evals/runners/run-trigger-evals.mjs)
 *   - Paired A/B trajectory evals (evals/runners/run-trajectory-evals.mjs)
 *
 * Usage:
 *   node evals/runners/run-evals.mjs --mode triggers|trajectories|all --harness claude|codex|agy|all [--concurrency N]
 */
import path from "node:path";
import { spawnSync } from "node:child_process";

const args = process.argv.slice(2);
if (args.includes("--help") || args.includes("-h") || args.length === 0) {
  console.log(`wundergraph/skills Multi-Harness Eval Runner

Usage:
  node evals/runners/run-evals.mjs --mode <triggers|trajectories|all> [options]

Options:
  --mode <mode>          triggers | trajectories | all (default: all)
  --harness <harness>    claude | codex | agy | all (default: all)
  --condition <cond>     both | baseline | treatment (trajectories only; default: both)
  --tasks <csv>          Comma-separated task IDs/prefixes (trajectories only)
  --concurrency <n>      Parallel workers per harness
  --merge                Merge partial task run into existing trajectories-<harness>.json
  --help                 Show this help message

Examples:
  node evals/runners/run-evals.mjs --mode triggers --harness all --concurrency 6
  node evals/runners/run-evals.mjs --mode trajectories --harness claude --condition both --concurrency 4
`);
  process.exit(0);
}

let mode = "all";
const forwarded = [];
for (let i = 0; i < args.length; i++) {
  if (args[i] === "--mode" && args[i + 1]) {
    mode = args[++i];
  } else {
    forwarded.push(args[i]);
  }
}

const dir = import.meta.dirname;
function runScript(scriptName, extraArgs) {
  const res = spawnSync(process.execPath, [path.join(dir, scriptName), ...extraArgs], { stdio: "inherit" });
  if (res.status !== 0) process.exit(res.status ?? 1);
}

if (mode === "triggers" || mode === "all") {
  runScript("run-trigger-evals.mjs", forwarded);
}
if (mode === "trajectories" || mode === "all") {
  runScript("run-trajectory-evals.mjs", forwarded);
}
if (mode !== "triggers" && mode !== "trajectories" && mode !== "all") {
  console.error(`Unknown --mode ${mode}; expected triggers, trajectories, or all.`);
  process.exit(2);
}
