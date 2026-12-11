#!/usr/bin/env node
/**
 * Paired A/B end-to-end trajectory eval runner across claude, codex, and agy.
 *
 * Captures pass/fail, deterministic check scores, wall-clock duration, turns,
 * exact token usage (input, cached, uncached, output, total), and USD cost (where reported)
 * for BOTH:
 *   - Condition A (baseline): clean isolated workspace with fixture only, NO skills, NO wg-skills on PATH.
 *   - Condition B (treatment): clean isolated workspace initialized via `wg-skills init` (13 skills + AGENTS.md/CLAUDE.md)
 *                              with `wg-skills` CLI on PATH.
 *
 * Usage:
 *   node evals/runners/run-trajectory-evals.mjs --harness claude|codex|agy|all [--condition both|baseline|treatment] [--tasks t1,t2] [--concurrency 4] [--merge]
 */
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { execFileSync, spawn } from "node:child_process";

const ROOT = path.resolve(import.meta.dirname, "../..");
const TRAJ_DIR = path.join(ROOT, "evals/trajectories");
const RESULTS_DIR = path.join(ROOT, "evals/results");
const TRANSCRIPTS_DIR = path.join(ROOT, "evals/tmp/transcripts");
const WG_BIN = path.join(ROOT, "bin/wg-skills");

fs.mkdirSync(RESULTS_DIR, { recursive: true });
fs.mkdirSync(TRANSCRIPTS_DIR, { recursive: true });

const HARNESS_BINS = {
  claude: process.env.CLAUDE_BIN || "claude",
  codex: process.env.CODEX_BIN || "codex",
  agy: process.env.AGY_BIN || "agy",
};

function parseArgs(argv) {
  const args = { harness: "all", condition: "both", tasks: null, concurrency: 4, merge: false, timeoutMs: 240000 };
  for (let i = 0; i < argv.length; i++) {
    if (argv[i] === "--harness" && argv[i + 1]) args.harness = argv[++i];
    else if (argv[i] === "--condition" && argv[i + 1]) args.condition = argv[++i];
    else if (argv[i] === "--tasks" && argv[i + 1]) args.tasks = argv[++i].split(",").map((s) => s.trim());
    else if (argv[i] === "--concurrency" && argv[i + 1]) args.concurrency = Number(argv[++i]);
    else if (argv[i] === "--timeout-ms" && argv[i + 1]) args.timeoutMs = Number(argv[++i]);
    else if (argv[i] === "--merge") args.merge = true;
  }
  return args;
}

function loadTasks(filter) {
  const dirs = fs
    .readdirSync(TRAJ_DIR, { withFileTypes: true })
    .filter((d) => d.isDirectory())
    .sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }));
  const tasks = [];
  for (const d of dirs) {
    const taskPath = path.join(TRAJ_DIR, d.name, "task.json");
    if (!fs.existsSync(taskPath)) continue;
    const meta = JSON.parse(fs.readFileSync(taskPath, "utf8"));
    if (filter && !filter.some((f) => meta.id === f || meta.id.startsWith(f + "-") || meta.id.startsWith(f))) continue;
    tasks.push({
      ...meta,
      dir: path.join(TRAJ_DIR, d.name),
      fixtureDir: path.join(TRAJ_DIR, d.name, "fixture"),
      verifyPath: path.join(TRAJ_DIR, d.name, "verify.mjs"),
    });
  }
  return tasks;
}

function runProcess(cmd, args, { stdinText, cwd, env, timeoutMs = 240000 }) {
  return new Promise((resolve) => {
    const started = Date.now();
    const child = spawn(cmd, args, { cwd, env, stdio: ["pipe", "pipe", "pipe"] });
    let stdout = "";
    let stderr = "";
    let timedOut = false;
    const timer = setTimeout(() => {
      timedOut = true;
      child.kill("SIGKILL");
    }, timeoutMs);

    child.stdout.on("data", (d) => (stdout += d.toString()));
    child.stderr.on("data", (d) => (stderr += d.toString()));
    child.on("error", (err) => {
      clearTimeout(timer);
      resolve({ code: -1, stdout, stderr: stderr + String(err), durationMs: Date.now() - started, timedOut });
    });
    child.on("close", (code) => {
      clearTimeout(timer);
      resolve({ code: code ?? -1, stdout, stderr, durationMs: Date.now() - started, timedOut });
    });
    if (stdinText !== undefined) {
      child.stdin.write(stdinText);
    }
    child.stdin.end();
  });
}

function prepareWorkspace(task, harness, condition) {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), `wg-eval-${harness}-${condition}-${task.id.slice(0, 8)}-`));
  fs.cpSync(task.fixtureDir, tmpDir, { recursive: true });
  // Isolate git root so no harness walks upward into the wundergraph-skills repo
  execFileSync("git", ["init", "-q"], { cwd: tmpDir, stdio: "ignore" });

  if (condition === "treatment") {
    execFileSync(WG_BIN, ["init", "--cwd", tmpDir, "--json"], { cwd: tmpDir, stdio: "ignore" });
  }
  return tmpDir;
}

function buildEnv(condition, workDir) {
  const env = { ...process.env, DO_NOT_TRACK: "1", WG_TELEMETRY_DISABLED: "1", PWD: workDir };
  delete env.OLDPWD;
  if (condition === "baseline") {
    for (const [k, v] of Object.entries(env)) {
      if (k !== "PATH" && typeof v === "string" && v.includes("wundergraph-skills")) {
        delete env[k];
      }
    }
  }
  const cleanPathParts = (env.PATH || "")
    .split(path.delimiter)
    .filter((p) => p && !p.includes("wundergraph-skills"));
  if (condition === "treatment") {
    env.PATH = [path.join(ROOT, "bin"), ...cleanPathParts].join(path.delimiter);
  } else {
    env.PATH = cleanPathParts.join(path.delimiter);
  }
  return env;
}

function extractUsage(harness, stdout) {
  const empty = {
    hasUsage: false,
    inputTokens: null,
    cachedInputTokens: null,
    uncachedInputTokens: null,
    outputTokens: null,
    thinkingTokens: null,
    totalTokens: null,
    numTurns: null,
    costUsd: null,
  };
  if (!stdout || !stdout.trim()) return empty;

  if (harness === "claude") {
    try {
      const parsed = JSON.parse(stdout);
      const u = parsed.usage || {};
      const baseIn = u.input_tokens || 0;
      const cacheCreate = u.cache_creation_input_tokens || 0;
      const cacheRead = u.cache_read_input_tokens || 0;
      const inputTokens = baseIn + cacheCreate + cacheRead;
      const uncachedInputTokens = baseIn + cacheCreate;
      const outputTokens = u.output_tokens || 0;
      const thinkingTokens = u.output_tokens_details?.thinking_tokens ?? null;
      return {
        hasUsage: inputTokens > 0 || outputTokens > 0,
        inputTokens,
        cachedInputTokens: cacheRead,
        uncachedInputTokens,
        outputTokens,
        thinkingTokens,
        totalTokens: inputTokens + outputTokens,
        numTurns: parsed.num_turns ?? null,
        costUsd: typeof parsed.total_cost_usd === "number" ? Number(parsed.total_cost_usd.toFixed(6)) : null,
      };
    } catch {
      return empty;
    }
  }

  if (harness === "codex") {
    let inputTokens = 0;
    let cachedInputTokens = 0;
    let outputTokens = 0;
    let thinkingTokens = 0;
    let turns = 0;
    let toolCalls = 0;
    for (const line of stdout.split("\n")) {
      const t = line.trim();
      if (!t.startsWith("{")) continue;
      try {
        const ev = JSON.parse(t);
        if (ev.type === "turn.completed" && ev.usage) {
          turns++;
          inputTokens += ev.usage.input_tokens || 0;
          cachedInputTokens += ev.usage.cached_input_tokens || 0;
          outputTokens += ev.usage.output_tokens || 0;
          thinkingTokens += ev.usage.reasoning_output_tokens || 0;
        } else if (ev.type === "item.completed" && (ev.item?.type === "command_execution" || ev.item?.type === "file_change")) {
          toolCalls++;
        }
      } catch {}
    }
    if (turns === 0) return empty;
    return {
      hasUsage: true,
      inputTokens,
      cachedInputTokens,
      uncachedInputTokens: Math.max(0, inputTokens - cachedInputTokens),
      outputTokens,
      thinkingTokens,
      totalTokens: inputTokens + outputTokens,
      numTurns: toolCalls || turns,
      costUsd: null,
    };
  }

  if (harness === "agy") {
    // Find the last JSON object in stdout (in case CLI prints any non-JSON preamble)
    const trimmed = stdout.trim();
    const candidates = [trimmed];
    const lastBrace = trimmed.lastIndexOf("\n{");
    if (lastBrace >= 0) candidates.unshift(trimmed.slice(lastBrace + 1));
    for (const cand of candidates) {
      try {
        const parsed = JSON.parse(cand);
        const u = parsed.usage || {};
        const inputTokens = u.input_tokens || 0;
        const cachedInputTokens = u.cache_read_tokens || 0;
        const outputTokens = u.output_tokens || 0;
        const thinkingTokens = u.thinking_tokens ?? null;
        const totalTokens = u.total_tokens || inputTokens + outputTokens;
        if (totalTokens > 0 || inputTokens > 0) {
          return {
            hasUsage: true,
            inputTokens,
            cachedInputTokens,
            uncachedInputTokens: Math.max(0, inputTokens - cachedInputTokens),
            outputTokens,
            thinkingTokens,
            totalTokens,
            numTurns: parsed.num_turns ?? null,
            costUsd: null,
          };
        }
      } catch {}
    }
    return empty;
  }

  return empty;
}

async function runSingle(task, harness, condition, timeoutMs) {
  const workDir = prepareWorkspace(task, harness, condition);
  const env = buildEnv(condition, workDir);
  let res;

  const effectivePrompt =
    condition === "baseline"
      ? `${task.prompt}\n\n(Evaluation constraint: work strictly inside the current workspace directory; do not read, search, or execute files from parent directories or other local repositories on this host.)`
      : task.prompt;

  try {
    if (harness === "claude") {
      res = await runProcess(
        HARNESS_BINS.claude,
        [
          "-p",
          "--model", "sonnet",
          "--effort", "medium",
          "--permission-mode", "bypassPermissions",
          "--no-session-persistence",
          "--output-format", "json",
          effectivePrompt,
        ],
        { cwd: workDir, env, timeoutMs }
      );
    } else if (harness === "codex") {
      const outFile = path.join(workDir, ".codex-final.txt");
      res = await runProcess(
        HARNESS_BINS.codex,
        [
          "exec",
          "-m", "gpt-6.2-astra",
          "-c", 'model_reasoning_effort="medium"',
          "-s", "workspace-write",
          "--ephemeral",
          "--json",
          "-o", outFile,
          "-",
        ],
        { stdinText: effectivePrompt, cwd: workDir, env, timeoutMs }
      );
    } else if (harness === "agy") {
      res = await runProcess(
        HARNESS_BINS.agy,
        [
          "--model", "gemini-4-neon-high",
          "--output-format", "json",
          "--dangerously-skip-permissions",
          "-p", effectivePrompt,
        ],
        { cwd: workDir, env, timeoutMs }
      );
    } else {
      throw new Error(`Unknown harness: ${harness}`);
    }

    // Run deterministic local verifier (uses repo's wg-skills binary plus AST/file checks)
    let verifyResult = { passed: false, checks: [] };
    try {
      const vRaw = execFileSync("node", [task.verifyPath, workDir, WG_BIN], {
        cwd: workDir,
        encoding: "utf8",
        stdio: ["ignore", "pipe", "pipe"],
      });
      verifyResult = JSON.parse(vRaw);
    } catch (err) {
      try {
        verifyResult = JSON.parse((err.stdout || "{}").trim());
      } catch {
        verifyResult = { passed: false, checks: [{ name: "verifier_error", pass: false, detail: String(err.stderr || err.message) }] };
      }
    }

    // Strip ephemeral temp workspace paths from persisted check details so results never leak local paths.
    const realWorkDir = (() => {
      try {
        return fs.realpathSync(workDir);
      } catch {
        return workDir;
      }
    })();
    const sanitizeDetail = (s) =>
      String(s || "")
        .split(realWorkDir)
        .join("<workspace>")
        .split(workDir)
        .join("<workspace>");
    if (Array.isArray(verifyResult.checks)) {
      verifyResult.checks = verifyResult.checks.map((c) => ({ ...c, detail: sanitizeDetail(c.detail) }));
    }

    const usage = extractUsage(harness, res.stdout);
    const combinedLog = `=== STDOUT ===\n${res.stdout}\n=== STDERR ===\n${res.stderr}\n=== VERIFY ===\n${JSON.stringify(verifyResult, null, 2)}\n`;
    const logPath = path.join(TRANSCRIPTS_DIR, `${harness}-${condition}-${task.id}.log`);
    fs.writeFileSync(logPath, combinedLog);

    const checksTotal = (verifyResult.checks || []).length;
    const checksPassed = (verifyResult.checks || []).filter((c) => c.pass).length;
    const usedWgSkills = /wg-skills/.test(res.stdout + "\n" + res.stderr);

    const tokStr = usage.hasUsage
      ? `tok=${(usage.totalTokens / 1000).toFixed(1)}k(out=${usage.outputTokens})` +
        (usage.costUsd != null ? ` $${usage.costUsd.toFixed(3)}` : "")
      : "tok=n/a";
    const mark = verifyResult.passed ? "PASS" : "FAIL";
    console.log(
      `  [${harness}/${condition}] ${mark} ${task.id}: ${checksPassed}/${checksTotal} checks (${(res.durationMs / 1000).toFixed(1)}s, ${tokStr}, turns=${usage.numTurns ?? "?"}, wg=${usedWgSkills}${res.timedOut ? ", TIMEOUT" : ""})`
    );
    if (!verifyResult.passed) {
      const failed = (verifyResult.checks || []).filter((c) => !c.pass).map((c) => `${c.name}(${c.detail.slice(0, 70)})`);
      console.log(`      failed: ${failed.join("; ")}`);
    }

    return {
      taskId: task.id,
      harness,
      condition,
      passed: Boolean(verifyResult.passed),
      checksPassed,
      checksTotal,
      checks: verifyResult.checks || [],
      durationMs: res.durationMs,
      timedOut: res.timedOut,
      exitCode: res.code,
      usedWgSkills,
      usage,
      numTurns: usage.numTurns,
      costUsd: usage.costUsd,
    };
  } finally {
    fs.rmSync(workDir, { recursive: true, force: true });
  }
}

async function runPool(items, concurrency, fn) {
  const results = new Array(items.length);
  let idx = 0;
  async function worker() {
    while (true) {
      const cur = idx++;
      if (cur >= items.length) return;
      results[cur] = await fn(items[cur], cur);
    }
  }
  await Promise.all(Array.from({ length: Math.min(concurrency, items.length) }, () => worker()));
  return results;
}

function summarize(rows) {
  const byCond = { baseline: [], treatment: [] };
  for (const r of rows) byCond[r.condition].push(r);

  const stat = (list) => {
    if (list.length === 0) return null;
    const passed = list.filter((r) => r.passed).length;
    const checksPassed = list.reduce((a, r) => a + r.checksPassed, 0);
    const checksTotal = list.reduce((a, r) => a + r.checksTotal, 0);
    const avgDurationMs = Math.round(list.reduce((a, r) => a + r.durationMs, 0) / list.length);
    const totalDurationMs = list.reduce((a, r) => a + r.durationMs, 0);
    const timedOutCount = list.filter((r) => r.timedOut).length;
    const wgUsed = list.filter((r) => r.usedWgSkills).length;

    const withUsage = list.filter((r) => r.usage?.hasUsage);
    const sumTotalTokens = withUsage.reduce((a, r) => a + (r.usage.totalTokens || 0), 0);
    const sumInputTokens = withUsage.reduce((a, r) => a + (r.usage.inputTokens || 0), 0);
    const sumUncachedInputTokens = withUsage.reduce((a, r) => a + (r.usage.uncachedInputTokens || 0), 0);
    const sumOutputTokens = withUsage.reduce((a, r) => a + (r.usage.outputTokens || 0), 0);
    const withCost = list.filter((r) => typeof r.usage?.costUsd === "number");
    const sumCostUsd = withCost.length > 0 ? Number(withCost.reduce((a, r) => a + r.usage.costUsd, 0).toFixed(4)) : null;
    const withTurns = list.filter((r) => typeof r.usage?.numTurns === "number");
    const avgTurns = withTurns.length > 0 ? Number((withTurns.reduce((a, r) => a + r.usage.numTurns, 0) / withTurns.length).toFixed(1)) : null;

    return {
      tasksPassed: passed,
      tasksTotal: list.length,
      taskPassRate: Number((passed / list.length).toFixed(4)),
      checksPassed,
      checksTotal,
      checkPassRate: Number((checksPassed / Math.max(1, checksTotal)).toFixed(4)),
      avgDurationMs,
      totalDurationMs,
      timedOutCount,
      usedWgSkillsCount: wgUsed,
      tokenSampleCount: withUsage.length,
      avgTotalTokens: withUsage.length > 0 ? Math.round(sumTotalTokens / withUsage.length) : null,
      avgInputTokens: withUsage.length > 0 ? Math.round(sumInputTokens / withUsage.length) : null,
      avgUncachedInputTokens: withUsage.length > 0 ? Math.round(sumUncachedInputTokens / withUsage.length) : null,
      avgOutputTokens: withUsage.length > 0 ? Math.round(sumOutputTokens / withUsage.length) : null,
      sumTotalTokens,
      sumOutputTokens,
      avgTurns,
      sumCostUsd,
      avgCostUsd: withCost.length > 0 ? Number((sumCostUsd / withCost.length).toFixed(4)) : null,
    };
  };

  const base = stat(byCond.baseline);
  const treat = stat(byCond.treatment);

  // Paired token comparison ONLY on tasks where BOTH baseline & treatment reported token usage
  const baseByTask = new Map(byCond.baseline.map((r) => [r.taskId, r]));
  const treatByTask = new Map(byCond.treatment.map((r) => [r.taskId, r]));
  let pairedCount = 0;
  let pairedBaseTok = 0;
  let pairedTreatTok = 0;
  let pairedBaseOut = 0;
  let pairedTreatOut = 0;
  let pairedBaseUncached = 0;
  let pairedTreatUncached = 0;
  let pairedBaseCost = 0;
  let pairedTreatCost = 0;
  let pairedCostCount = 0;
  for (const [tid, br] of baseByTask) {
    const tr = treatByTask.get(tid);
    if (br?.usage?.hasUsage && tr?.usage?.hasUsage) {
      pairedCount++;
      pairedBaseTok += br.usage.totalTokens || 0;
      pairedTreatTok += tr.usage.totalTokens || 0;
      pairedBaseOut += br.usage.outputTokens || 0;
      pairedTreatOut += tr.usage.outputTokens || 0;
      pairedBaseUncached += br.usage.uncachedInputTokens || 0;
      pairedTreatUncached += tr.usage.uncachedInputTokens || 0;
      if (typeof br.usage.costUsd === "number" && typeof tr.usage.costUsd === "number") {
        pairedCostCount++;
        pairedBaseCost += br.usage.costUsd;
        pairedTreatCost += tr.usage.costUsd;
      }
    }
  }

  const lift =
    base && treat
      ? {
          taskPassRateDelta: Number((treat.taskPassRate - base.taskPassRate).toFixed(4)),
          checkPassRateDelta: Number((treat.checkPassRate - base.checkPassRate).toFixed(4)),
          tasksPassedDelta: treat.tasksPassed - base.tasksPassed,
          checksPassedDelta: treat.checksPassed - base.checksPassed,
          speedupFactor: treat.avgDurationMs > 0 ? Number((base.avgDurationMs / treat.avgDurationMs).toFixed(2)) : null,
          timeSavedPct: base.avgDurationMs > 0 ? Number(((1 - treat.avgDurationMs / base.avgDurationMs) * 100).toFixed(1)) : null,
          pairedTokenTasks: pairedCount,
          pairedTotalTokensSaved: pairedCount > 0 ? pairedBaseTok - pairedTreatTok : null,
          pairedTotalTokensSavedPct: pairedBaseTok > 0 ? Number(((1 - pairedTreatTok / pairedBaseTok) * 100).toFixed(1)) : null,
          pairedOutputTokensSavedPct: pairedBaseOut > 0 ? Number(((1 - pairedTreatOut / pairedBaseOut) * 100).toFixed(1)) : null,
          pairedUncachedInputSavedPct: pairedBaseUncached > 0 ? Number(((1 - pairedTreatUncached / pairedBaseUncached) * 100).toFixed(1)) : null,
          pairedCostSavedPct: pairedCostCount > 0 && pairedBaseCost > 0 ? Number(((1 - pairedTreatCost / pairedBaseCost) * 100).toFixed(1)) : null,
        }
      : null;

  return { baseline: base, treatment: treat, lift };
}

async function main() {
  if (!fs.existsSync(WG_BIN)) {
    console.error(`Missing ${WG_BIN}; build it first with: CGO_ENABLED=0 go build -o bin/wg-skills ./cli/cmd/wg-skills`);
    process.exit(1);
  }
  const args = parseArgs(process.argv.slice(2));
  const tasks = loadTasks(args.tasks);
  const harnesses = args.harness === "all" ? ["claude", "codex", "agy"] : [args.harness];
  const conditions = args.condition === "both" ? ["baseline", "treatment"] : [args.condition];

  for (const harness of harnesses) {
    const jobs = [];
    for (const task of tasks) {
      for (const condition of conditions) {
        jobs.push({ task, harness, condition });
      }
    }
    console.log(`\n=== Running Trajectory Eval: ${harness} (${tasks.length} tasks x ${conditions.length} conditions = ${jobs.length} runs, concurrency=${args.concurrency}) ===`);
    const newRows = await runPool(jobs, args.concurrency, (j) => runSingle(j.task, j.harness, j.condition, args.timeoutMs));
    const outPath = path.join(RESULTS_DIR, `trajectories-${harness}.json`);
    let rows = newRows;
    if (args.merge && fs.existsSync(outPath)) {
      const prev = JSON.parse(fs.readFileSync(outPath, "utf8"));
      const map = new Map();
      for (const r of prev.rows || []) map.set(`${r.taskId}::${r.condition}`, r);
      for (const r of newRows) map.set(`${r.taskId}::${r.condition}`, r);
      rows = [...map.values()].sort((a, b) =>
        `${a.taskId}::${a.condition}`.localeCompare(`${b.taskId}::${b.condition}`, undefined, { numeric: true })
      );
    }
    const summary = summarize(rows);
    fs.writeFileSync(
      outPath,
      JSON.stringify({ harness, timestamp: new Date().toISOString(), summary, rows }, null, 2) + "\n"
    );
    console.log(`\nSummary [${harness}]:`, JSON.stringify(summary, null, 2));
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
