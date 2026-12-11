#!/usr/bin/env node
/**
 * Confidentiality & internal-leak scanner across every public/distributable file
 * in the repository.
 *
 * By default checks for internal issue-tracker references and local machine-path
 * leaks. Pass `--patterns-file <path>` (or set `WG_CONFIDENTIAL_PATTERNS_FILE`) to
 * load an additional private regex blocklist (one regex per line, `#` comments).
 * Never prints matched values to stdout/stderr to avoid echoing sensitive strings in logs.
 */
import fs from "node:fs";
import path from "node:path";

const ROOT = process.cwd();

const SKIP_DIRS = new Set([
  ".git",
  "node_modules",
  "bin",
  "dist",
  "tmp",
]);

const SKIP_REL_PREFIXES = [
  "packaging/npm/dist",
  "evals/tmp",
  "evals/results/transcripts",
];

const BINARY_EXTS = new Set([".png", ".jpg", ".jpeg", ".webp", ".gif", ".ico", ".tgz", ".zip", ".gz"]);

// Generic hygiene rules safe to keep in a public repository (constructed without literal trigger strings).
const BUILTIN_PATTERNS = [
  { id: "builtin-linear-org", re: new RegExp("linear\\.app/" + "wundergraph", "i") },
  { id: "builtin-eng-ticket", re: /\bENG-\d{4,}\b/ },
  { id: "builtin-support-thread-id", re: /\bP[23]\d{3}\.\d+\b/ },
  { id: "builtin-call-id", re: /\bC-[A-Za-z0-9_-]{6,}\.\d+\b/ },
  { id: "builtin-macos-tmpdir", re: new RegExp("/var/" + "folders/", "i") },
  { id: "builtin-macos-home", re: new RegExp("/Us" + "ers/[A-Za-z0-9._-]+/", "i") },
];

function parseArgs(argv) {
  let patternsFile = process.env.WG_CONFIDENTIAL_PATTERNS_FILE || "";
  for (let i = 0; i < argv.length; i++) {
    if (argv[i] === "--patterns-file" && argv[i + 1]) {
      patternsFile = argv[++i];
    }
  }
  return { patternsFile };
}

function loadExtraPatterns(filePath) {
  if (!filePath) return [];
  const raw = fs.readFileSync(filePath, "utf8");
  const out = [];
  let idx = 0;
  for (const line of raw.split("\n")) {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith("#")) continue;
    idx++;
    out.push({ id: `private-rule-${idx}`, re: new RegExp(trimmed, "i") });
  }
  return out;
}

const { patternsFile } = parseArgs(process.argv.slice(2));
const ALL_PATTERNS = [...BUILTIN_PATTERNS, ...loadExtraPatterns(patternsFile)];

const leaks = [];
let filesScanned = 0;

function shouldSkipRel(rel) {
  const norm = rel.split(path.sep).join("/");
  return SKIP_REL_PREFIXES.some((p) => norm === p || norm.startsWith(p + "/"));
}

function scanFile(fullPath) {
  const rel = path.relative(ROOT, fullPath);
  if (shouldSkipRel(rel)) return;
  if (BINARY_EXTS.has(path.extname(fullPath).toLowerCase())) return;
  const stat = fs.statSync(fullPath);
  if (stat.size > 2 * 1024 * 1024) return;
  const content = fs.readFileSync(fullPath, "utf8");
  filesScanned++;
  const lines = content.split("\n");
  for (let i = 0; i < lines.length; i++) {
    for (const rule of ALL_PATTERNS) {
      if (rule.re.test(lines[i])) {
        // Never print the matched value so sensitive tokens/names are never echoed to CI logs.
        leaks.push(`${rel}:${i + 1}: matched confidential/hygiene rule '${rule.id}'`);
      }
    }
  }
}

function walk(dir) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (SKIP_DIRS.has(entry.name)) continue;
    const child = path.join(dir, entry.name);
    const rel = path.relative(ROOT, child);
    if (shouldSkipRel(rel)) continue;
    if (entry.isDirectory()) walk(child);
    else scanFile(child);
  }
}

walk(ROOT);

if (leaks.length > 0) {
  for (const l of leaks) console.error(`LEAK: ${l}`);
  console.error(`\nConfidentiality check FAILED with ${leaks.length} finding(s) across ${filesScanned} files.`);
  process.exit(1);
}
console.log(
  `Confidentiality check PASSED: 0 leaks across ${filesScanned} public/distributable files` +
    (patternsFile ? ` (with ${ALL_PATTERNS.length} total rules including private blocklist).` : ".")
);
