#!/usr/bin/env node
/**
 * Suite-wide skill trigger & collision eval runner across claude, codex, and agy.
 *
 * Reads Tier-1 frontmatter (name + description only) from skills/ and tests each
 * prompt in evals/triggers/suite.json independently (zero cross-prompt anchoring).
 *
 * Usage:
 *   node evals/runners/run-trigger-evals.mjs --harness claude|codex|agy|all [--concurrency 6]
 */
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { spawn } from "node:child_process";

const ROOT = path.resolve(import.meta.dirname, "../..");
const SUITE_PATH = path.join(ROOT, "evals/triggers/suite.json");
const RESULTS_DIR = path.join(ROOT, "evals/results");
fs.mkdirSync(RESULTS_DIR, { recursive: true });

const HARNESS_BINS = {
  claude: process.env.CLAUDE_BIN || "claude",
  codex: process.env.CODEX_BIN || "codex",
  agy: process.env.AGY_BIN || "agy",
};

function parseArgs(argv) {
  const args = { harness: "all", concurrency: 6, limit: 0 };
  for (let i = 0; i < argv.length; i++) {
    if (argv[i] === "--harness" && argv[i + 1]) args.harness = argv[++i];
    else if (argv[i] === "--concurrency" && argv[i + 1]) args.concurrency = Number(argv[++i]);
    else if (argv[i] === "--limit" && argv[i + 1]) args.limit = Number(argv[++i]);
  }
  return args;
}

function loadSkillCatalog() {
  const skillsDir = path.join(ROOT, "skills");
  const entries = fs.readdirSync(skillsDir, { withFileTypes: true }).filter((d) => d.isDirectory()).sort((a, b) => a.name.localeCompare(b.name));
  const catalog = [];
  for (const entry of entries) {
    const mdPath = path.join(skillsDir, entry.name, "SKILL.md");
    if (!fs.existsSync(mdPath)) continue;
    const raw = fs.readFileSync(mdPath, "utf8");
    const m = raw.match(/^---\n([\s\S]*?)\n---/);
    if (!m) continue;
    const lines = m[1].split("\n");
    let name = "";
    let desc = "";
    for (let i = 0; i < lines.length; i++) {
      const nm = lines[i].match(/^name:\s*(.+)$/);
      if (nm) name = nm[1].trim().replace(/^["']|["']$/g, "");
      if (/^description:\s*>-?\s*$/.test(lines[i])) {
        const parts = [];
        while (i + 1 < lines.length && /^\s+/.test(lines[i + 1])) {
          parts.push(lines[++i].trim());
        }
        desc = parts.join(" ");
      } else {
        const dm = lines[i].match(/^description:\s*(.+)$/);
        if (dm) desc = dm[1].trim().replace(/^["']|["']$/g, "");
      }
    }
    catalog.push({ name, description: desc });
  }
  return catalog;
}

function buildRouterPrompt(catalog, userPrompt) {
  const list = catalog.map((s) => `- ${s.name}: ${s.description}`).join("\n");
  return [
    "You are an agent skill router deciding which single skill (if any) to activate for a user request.",
    "Available skills (name and description):",
    list,
    "",
    "Rules:",
    "- Choose the SINGLE best-matching skill name from the list above, OR output `none` if none of the skills apply.",
    "- Do NOT use any tools. Do NOT run any commands. Reply ONLY with a single JSON object of the form: {\"skill\":\"<name-or-none>\"}",
    "",
    `User request: ${userPrompt}`,
  ].join("\n");
}

function extractSkillFromOutput(text, validNames) {
  const trimmed = (text || "").trim();
  // Try JSON objects from end backwards
  const jsonMatches = [...trimmed.matchAll(/\{[^{}]*"skill"\s*:\s*"([^"]+)"[^{}]*\}/g)];
  if (jsonMatches.length > 0) {
    const candidate = jsonMatches[jsonMatches.length - 1][1].trim();
    if (candidate === "none" || validNames.has(candidate)) return candidate;
  }
  // Fallback: direct token match
  for (const name of validNames) {
    if (trimmed.includes(name)) return name;
  }
  if (/\bnone\b/i.test(trimmed)) return "none";
  return "PARSE_ERROR";
}

function runProcess(cmd, args, { stdinText, cwd, timeoutMs = 120000 }) {
  return new Promise((resolve) => {
    const started = Date.now();
    const child = spawn(cmd, args, { cwd, env: process.env, stdio: ["pipe", "pipe", "pipe"] });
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

async function invokeHarness(harness, promptText) {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), `wg-trig-${harness}-`));
  try {
    if (harness === "claude") {
      const res = await runProcess(
        HARNESS_BINS.claude,
        ["-p", "--model", "sonnet", "--effort", "low", "--permission-mode", "bypassPermissions", "--no-session-persistence", promptText],
        { cwd: tmpDir, timeoutMs: 90000 }
      );
      return { raw: res.stdout, stderr: res.stderr, code: res.code, durationMs: res.durationMs };
    }
    if (harness === "codex") {
      const outFile = path.join(tmpDir, "out.txt");
      const res = await runProcess(
        HARNESS_BINS.codex,
        ["exec", "-m", "gpt-6.2-astra", "-c", 'model_reasoning_effort="low"', "-s", "read-only", "--skip-git-repo-check", "--ephemeral", "-o", outFile, "-"],
        { stdinText: promptText, cwd: tmpDir, timeoutMs: 90000 }
      );
      const raw = fs.existsSync(outFile) ? fs.readFileSync(outFile, "utf8") : res.stdout;
      return { raw, stderr: res.stderr, code: res.code, durationMs: res.durationMs };
    }
    if (harness === "agy") {
      const res = await runProcess(
        HARNESS_BINS.agy,
        ["--model", "gemini-4-neon-high", "--dangerously-skip-permissions", "-p", promptText],
        { cwd: tmpDir, timeoutMs: 90000 }
      );
      return { raw: res.stdout, stderr: res.stderr, code: res.code, durationMs: res.durationMs };
    }
    throw new Error(`Unknown harness: ${harness}`);
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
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

function scoreResults(rows) {
  let tp = 0, fp = 0, fn = 0, tn = 0, wrongSkill = 0;
  const confusions = [];
  for (const r of rows) {
    const expPos = r.expected !== "none";
    const predPos = r.predicted !== "none" && r.predicted !== "PARSE_ERROR";
    if (expPos && r.predicted === r.expected) {
      tp++;
    } else if (!expPos && r.predicted === "none") {
      tn++;
    } else if (!expPos && predPos) {
      fp++;
      confusions.push({ id: r.id, category: r.category, expected: r.expected, predicted: r.predicted });
    } else if (expPos && !predPos) {
      fn++;
      confusions.push({ id: r.id, category: r.category, expected: r.expected, predicted: r.predicted });
    } else {
      // Expected skill A, predicted skill B -> counts as both FP for B and FN for A
      wrongSkill++;
      fp++;
      fn++;
      confusions.push({ id: r.id, category: r.category, expected: r.expected, predicted: r.predicted });
    }
  }
  const total = rows.length;
  const exact = tp + tn;
  const precision = tp + fp > 0 ? tp / (tp + fp) : 1;
  const recall = tp + fn > 0 ? tp / (tp + fn) : 1;
  const negTotal = rows.filter((r) => r.expected === "none").length;
  const negRejection = negTotal > 0 ? tn / negTotal : 1;
  return {
    total,
    exact,
    accuracy: Number((exact / total).toFixed(4)),
    precision: Number(precision.toFixed(4)),
    recall: Number(recall.toFixed(4)),
    negativeRejection: Number(negRejection.toFixed(4)),
    tp,
    tn,
    fp,
    fn,
    wrongSkill,
    confusions,
  };
}

async function main() {
  const args = parseArgs(process.argv.slice(2));
  const suite = JSON.parse(fs.readFileSync(SUITE_PATH, "utf8"));
  const catalog = loadSkillCatalog();
  const validNames = new Set(catalog.map((c) => c.name));
  const cases = args.limit > 0 ? suite.cases.slice(0, args.limit) : suite.cases;
  const harnesses = args.harness === "all" ? ["claude", "codex", "agy"] : [args.harness];

  for (const harness of harnesses) {
    console.log(`\n=== Running Trigger Eval: ${harness} (${cases.length} cases, concurrency=${args.concurrency}) ===`);
    const rows = await runPool(cases, args.concurrency, async (tc) => {
      const promptText = buildRouterPrompt(catalog, tc.prompt);
      const res = await invokeHarness(harness, promptText);
      const predicted = extractSkillFromOutput(res.raw, validNames);
      const ok = predicted === tc.expected;
      const mark = ok ? "PASS" : "FAIL";
      console.log(`  [${harness}] ${mark} ${tc.id} (${tc.category}): expected=${tc.expected} got=${predicted} (${res.durationMs}ms)`);
      return {
        id: tc.id,
        category: tc.category,
        expected: tc.expected,
        predicted,
        ok,
        durationMs: res.durationMs,
        exitCode: res.code,
        rawSnippet: (res.raw || "").trim().slice(0, 200),
      };
    });
    const metrics = scoreResults(rows);
    const outPath = path.join(RESULTS_DIR, `triggers-${harness}.json`);
    fs.writeFileSync(
      outPath,
      JSON.stringify({ harness, timestamp: new Date().toISOString(), skillCount: catalog.length, metrics, rows }, null, 2) + "\n"
    );
    console.log(
      `Summary [${harness}]: accuracy=${(metrics.accuracy * 100).toFixed(1)}% (${metrics.exact}/${metrics.total}) precision=${(metrics.precision * 100).toFixed(1)}% recall=${(metrics.recall * 100).toFixed(1)}% negReject=${(metrics.negativeRejection * 100).toFixed(1)}% -> ${outPath}`
    );
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
