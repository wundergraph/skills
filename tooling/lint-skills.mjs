#!/usr/bin/env node
/**
 * Strict Agent Skills linter:
 * 1. agentskills.io frontmatter spec (portable keys only, name==folder, length caps, no XML)
 * 2. Progressive disclosure budgets (desc 120-500 chars, suite <= 2500 tok, body <= 500 lines)
 * 3. 1-hop references/ integrity (no ../ escapes, no orphan refs, no chained ref->ref, TOC >100 lines)
 * 4. Script hygiene (file extensions required for Tessl, zero curl|sh)
 * 5. CLI-Command Drift Check: validates every `wg-skills ...` and `sh scripts/wg.sh ...`
 *    command & flag in skills/** against compiled `./bin/wg-skills commands --json`.
 */
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";

const ROOT = process.cwd();
const skillsRoot = path.join(ROOT, "skills");
const binPath = path.join(ROOT, "bin", "wg-skills");

const ALLOWED_KEYS = new Set(["name", "description", "license", "compatibility", "metadata", "allowed-tools"]);
const errors = [];
const warnings = [];

function fail(msg) {
  errors.push(msg);
}
function warn(msg) {
  warnings.push(msg);
}

// Load live CLI command registry for zero-drift verification
if (!fs.existsSync(binPath)) {
  console.error(`Missing CLI binary at ${binPath}. Build it first with: go build -o bin/wg-skills ./cli/cmd/wg-skills`);
  process.exit(1);
}
const catalogRaw = execFileSync(binPath, ["commands", "--json"], {
  encoding: "utf8",
  env: { ...process.env, DO_NOT_TRACK: "1", NO_COLOR: "1" },
});
const catalog = JSON.parse(catalogRaw).data;
const globalFlags = new Set(catalog.globalFlags.map((f) => f.name));
const commandsByPath = new Map();
for (const c of catalog.commands) {
  const fset = new Set([...globalFlags, ...(c.flags || []).map((f) => f.name)]);
  commandsByPath.set(c.path, fset);
}

function parseFrontmatter(md, relPath) {
  if (!md.startsWith("---\n")) {
    fail(`${relPath}: missing YAML frontmatter opener '---'`);
    return null;
  }
  const end = md.indexOf("\n---\n", 4);
  if (end < 0) {
    fail(`${relPath}: missing YAML frontmatter closer '---'`);
    return null;
  }
  const block = md.slice(4, end);
  const topKeys = [];
  for (const line of block.split("\n")) {
    const m = line.match(/^([a-zA-Z0-9_-]+):/);
    if (m) topKeys.push(m[1]);
  }
  for (const k of topKeys) {
    if (!ALLOWED_KEYS.has(k)) {
      fail(`${relPath}: non-portable top-level frontmatter key '${k}'`);
    }
  }
  const lines = block.split("\n");
  let name = "";
  let description = "";
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    const km = line.match(/^([a-zA-Z0-9_-]+):\s*(.*)$/);
    if (!km) continue;
    const [, key, rest] = km;
    if (key === "name") {
      name = rest.trim().replace(/^["']|["']$/g, "");
    } else if (key === "description") {
      if (rest.trim() === ">" || rest.trim() === ">-" || rest.trim() === "|" || rest.trim() === "|-") {
        const parts = [];
        for (let j = i + 1; j < lines.length; j++) {
          if (/^[a-zA-Z0-9_-]+:/.test(lines[j])) break;
          if (lines[j].trim()) parts.push(lines[j].trim());
        }
        description = parts.join(" ");
      } else {
        description = rest.trim().replace(/^["']|["']$/g, "");
      }
    }
  }
  return { name, description, body: md.slice(end + 5) };
}

function checkCliCommandsInMarkdown(md, relPath) {
  const lines = md.split("\n");
  let inFrontmatter = lines[0] === "---";
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    if (i > 0 && inFrontmatter) {
      if (line === "---") inFrontmatter = false;
      continue;
    }
    const re = /(?:wg-skills|sh scripts\/wg\.sh)\s+([^\n`|;]+)/g;
    let m;
    while ((m = re.exec(line)) !== null) {
      let rest = m[1].trim();
      // Stop at prose punctuation or closing quote/paren/backtick
      rest = rest.replace(/[.,;)]+$/, "").trim();
      if (!rest || rest.startsWith("...") || rest.startsWith("<") || rest.startsWith(">") || rest.startsWith("binary") || rest.startsWith("version") && rest.includes(">=")) continue;
      const tokens = rest.split(/\s+/).filter(Boolean);
      if (tokens.length === 0) continue;
      if (tokens[0] === ">=" || tokens[0] === "v1.0.0" || tokens[0] === "commands" && tokens[1] === "and") continue;

      // Match longest command prefix before first flag or placeholder
      const nonFlags = [];
      for (const tok of tokens) {
        if (tok.startsWith("-") || tok.startsWith("<") || tok.includes("...")) break;
        nonFlags.push(tok);
      }
      if (nonFlags.length === 0) continue;

      let matchedPath = null;
      let consumed = 0;
      for (let n = nonFlags.length; n >= 1; n--) {
        const cand = nonFlags.slice(0, n).join(" ");
        if (commandsByPath.has(cand)) {
          matchedPath = cand;
          consumed = n;
          break;
        }
      }
      if (!matchedPath) {
        fail(`${relPath}:${i + 1}: references unregistered CLI command '${nonFlags.join(" ")}'`);
        continue;
      }

      const validFlags = commandsByPath.get(matchedPath);
      for (const tok of tokens.slice(consumed)) {
        if (!tok.startsWith("--")) continue;
        const flagName = tok.slice(2).split("=")[0].replace(/[^a-z0-9-]/gi, "");
        if (!flagName || flagName === "schema" || flagName === "describe") continue;
        if (!validFlags.has(flagName)) {
          fail(`${relPath}:${i + 1}: command '${matchedPath}' has no flag '--${flagName}'`);
        }
      }
    }
  }
}

const skillDirs = fs
  .readdirSync(skillsRoot, { withFileTypes: true })
  .filter((d) => d.isDirectory())
  .map((d) => d.name)
  .sort();

let totalTier1Chars = 0;

for (const dir of skillDirs) {
  const skillDir = path.join(skillsRoot, dir);
  const skillMdPath = path.join(skillDir, "SKILL.md");
  const relSkill = `skills/${dir}/SKILL.md`;
  if (!fs.existsSync(skillMdPath)) {
    fail(`${relSkill}: missing SKILL.md`);
    continue;
  }
  const md = fs.readFileSync(skillMdPath, "utf8");
  const lineCount = md.split("\n").length;
  if (lineCount > 500) fail(`${relSkill}: ${lineCount} lines exceeds hard 500-line cap`);
  else if (lineCount > 300) warn(`${relSkill}: ${lineCount} lines exceeds 300-line target`);

  const fm = parseFrontmatter(md, relSkill);
  if (fm) {
    if (fm.name !== dir) fail(`${relSkill}: frontmatter name '${fm.name}' !== folder '${dir}'`);
    if (!/^[a-z0-9]+(-[a-z0-9]+)*$/.test(fm.name) || fm.name.length > 64) {
      fail(`${relSkill}: invalid skill name '${fm.name}'`);
    }
    if (/<[^>]+>/.test(fm.name) || /<[^>]+>/.test(fm.description)) {
      fail(`${relSkill}: XML tags disallowed in name/description`);
    }
    if (fm.description.length < 120 || fm.description.length > 500) {
      fail(`${relSkill}: description length ${fm.description.length} outside [120, 500]`);
    }
    if (!/use when/i.test(fm.description)) {
      fail(`${relSkill}: description must state 'Use when...' trigger criteria`);
    }
    if (!/do not use/i.test(fm.description)) {
      fail(`${relSkill}: description must state 'Do not use...' negative boundary`);
    }
    totalTier1Chars += fm.name.length + fm.description.length;
  }

  checkCliCommandsInMarkdown(md, relSkill);

  // Check relative links & 1-hop references
  const linkedRefs = new Set();
  for (const m of md.matchAll(/\]\(([^)#]+)(?:#[^)]+)?\)/g)) {
    const target = m[1];
    if (/^https?:/.test(target)) continue;
    if (target.includes("..")) {
      fail(`${relSkill}: disallowed parent traversal link '${target}'`);
      continue;
    }
    const resolved = path.join(skillDir, target);
    if (!fs.existsSync(resolved)) {
      fail(`${relSkill}: broken relative link '${target}'`);
    }
    if (target.startsWith("references/")) linkedRefs.add(target);
  }

  const refsDir = path.join(skillDir, "references");
  if (fs.existsSync(refsDir)) {
    for (const f of fs.readdirSync(refsDir)) {
      const refRel = `references/${f}`;
      const fullRef = path.join(refsDir, f);
      if (!linkedRefs.has(refRel)) {
        fail(`${relSkill}: unlinked orphan reference '${refRel}'`);
      }
      const refText = fs.readFileSync(fullRef, "utf8");
      const refLines = refText.split("\n").length;
      if (refLines > 100 && !/##\s*(contents|table of contents)/i.test(refText)) {
        fail(`skills/${dir}/${refRel}: ${refLines} lines (>100) requires a Table of Contents`);
      }
      // Enforce strictly 1-hop: references must not chain to other references/*.md
      for (const rm of refText.matchAll(/\]\(([^)#]+)\)/g)) {
        if (rm[1].endsWith(".md") && !/^https?:/.test(rm[1])) {
          fail(`skills/${dir}/${refRel}: multi-hop markdown link '${rm[1]}' violates 1-hop rule`);
        }
      }
      checkCliCommandsInMarkdown(refText, `skills/${dir}/${refRel}`);
    }
  }

  // Script hygiene
  const scriptsDir = path.join(skillDir, "scripts");
  if (fs.existsSync(scriptsDir)) {
    for (const sf of fs.readdirSync(scriptsDir)) {
      if (!path.extname(sf)) {
        fail(`skills/${dir}/scripts/${sf}: scripts must have a file extension (e.g. .sh) for registry compatibility`);
      }
      const sc = fs.readFileSync(path.join(scriptsDir, sf), "utf8");
      if (/curl\s+[^|\n]*\|\s*(?:ba)?sh/i.test(sc)) {
        fail(`skills/${dir}/scripts/${sf}: disallowed 'curl | sh' pattern inside skill script`);
      }
    }
  }
}

const estTokens = Math.ceil(totalTier1Chars / 4);
if (estTokens > 2500) {
  fail(`Suite Tier-1 metadata budget exceeded: ~${estTokens} tokens (> 2500 limit)`);
}

for (const w of warnings) console.warn(`WARN: ${w}`);
if (errors.length > 0) {
  for (const e of errors) console.error(`ERROR: ${e}`);
  console.error(`\nSkill lint failed with ${errors.length} error(s).`);
  process.exit(1);
}
console.log(
  `Skill lint passed: ${skillDirs.length} skills validated, ~${estTokens} Tier-1 tokens (limit 2500), 0 CLI-command drift errors.`
);
