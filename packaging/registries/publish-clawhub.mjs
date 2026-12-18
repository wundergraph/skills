#!/usr/bin/env node
/**
 * Idempotent CI publisher for ClawHub (@wundergraph, all skills under skills/).
 *
 * - Verifies ClawHub authentication (`whoami`) before publishing.
 * - For each skill directory in `skills/`, checks whether `@<owner>/<slug>@<version>`
 *   is already registered via `clawhub skill publication`. If so, skips cleanly.
 * - Publishes missing skills with pinned GitHub source metadata and bounded retries.
 *
 * Usage:
 *   node packaging/registries/publish-clawhub.mjs [--dry-run] [--version <semver>] [--owner wundergraph]
 */
import { execFileSync, spawnSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";

const ROOT = process.cwd();
const meta = JSON.parse(fs.readFileSync(path.join(ROOT, "release-meta.json"), "utf8"));

function parseArgs(argv) {
  const opts = {
    version: meta.version,
    owner: "wundergraph",
    repo: "wundergraph/skills",
    ref: "main",
    commit: process.env.GITHUB_SHA || "",
    clawhubBin: process.env.CLAWHUB_BIN || "",
    clawhubPkgVersion: "0.28.0",
    dryRun: false,
    retries: 3,
    retryDelayMs: 10_000,
  };
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a === "--dry-run") opts.dryRun = true;
    else if (a === "--version" && argv[i + 1]) opts.version = argv[++i];
    else if (a === "--owner" && argv[i + 1]) opts.owner = argv[++i];
    else if (a === "--repo" && argv[i + 1]) opts.repo = argv[++i];
    else if (a === "--ref" && argv[i + 1]) opts.ref = argv[++i];
    else if (a === "--commit" && argv[i + 1]) opts.commit = argv[++i];
    else if (a === "--clawhub-bin" && argv[i + 1]) opts.clawhubBin = argv[++i];
    else if (a === "--retries" && argv[i + 1]) opts.retries = Math.max(1, Number(argv[++i]) || 3);
    else if (a === "--retry-delay-ms" && argv[i + 1]) opts.retryDelayMs = Math.max(0, Number(argv[++i]) || 10_000);
    else {
      console.error(`Unknown argument: ${a}`);
      process.exit(2);
    }
  }
  if (!opts.commit) {
    opts.commit = execFileSync("git", ["rev-parse", "HEAD"], { cwd: ROOT, encoding: "utf8" }).trim();
  }
  return opts;
}

function resolveRunner(opts) {
  if (opts.clawhubBin) {
    return { bin: opts.clawhubBin, prefix: [] };
  }
  const probe = spawnSync("clawhub", ["--cli-version"], { encoding: "utf8" });
  if (!probe.error && probe.status === 0) {
    return { bin: "clawhub", prefix: [] };
  }
  return { bin: "npx", prefix: ["--yes", `clawhub@${opts.clawhubPkgVersion}`] };
}

function runClawhub(runner, args) {
  const res = spawnSync(runner.bin, [...runner.prefix, "--no-input", ...args], {
    cwd: ROOT,
    encoding: "utf8",
    env: process.env,
  });
  if (res.error) {
    return { status: 1, stdout: res.stdout || "", stderr: `${res.stderr || ""}\n${res.error.message}`.trim() };
  }
  return { status: res.status ?? 1, stdout: res.stdout || "", stderr: res.stderr || "" };
}

function extractJSON(text) {
  const start = text.indexOf("{");
  const end = text.lastIndexOf("}");
  if (start < 0 || end <= start) return null;
  try {
    return JSON.parse(text.slice(start, end + 1));
  } catch {
    return null;
  }
}

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function checkPublication(runner, owner, slug, version) {
  const res = runClawhub(runner, [
    "skill",
    "publication",
    `@${owner}/${slug}`,
    "--version",
    version,
    "--json",
  ]);
  if (res.status !== 0) return null;
  const parsed = extractJSON(res.stdout);
  if (parsed?.publication?.version === version) {
    return parsed.publication;
  }
  return null;
}

function listSkills() {
  const skillsDir = path.join(ROOT, "skills");
  return fs
    .readdirSync(skillsDir, { withFileTypes: true })
    .filter((d) => d.isDirectory() && fs.existsSync(path.join(skillsDir, d.name, "SKILL.md")))
    .map((d) => {
      const slug = d.name;
      const md = fs.readFileSync(path.join(skillsDir, slug, "SKILL.md"), "utf8");
      const h1 = (md.match(/^#\s+(.+)$/m)?.[1] || slug).trim().slice(0, 60);
      return { slug, name: h1, relPath: `skills/${slug}` };
    })
    .sort((a, b) => a.slug.localeCompare(b.slug));
}

function appendSummary(line) {
  const summaryPath = process.env.GITHUB_STEP_SUMMARY;
  if (summaryPath) {
    fs.appendFileSync(summaryPath, `${line}\n`, "utf8");
  }
}

async function main() {
  const opts = parseArgs(process.argv.slice(2));
  const runner = resolveRunner(opts);

  // 1. Verify authentication before touching any skills.
  const whoami = runClawhub(runner, ["whoami"]);
  if (whoami.status !== 0) {
    console.error("ClawHub authentication check failed. Run `clawhub login --token <token>` first.");
    if (whoami.stderr) process.stderr.write(whoami.stderr);
    process.exit(whoami.status);
  }
  console.log(`ClawHub authenticated: ${(whoami.stdout || "").trim()}`);

  const skills = listSkills();
  if (skills.length === 0) {
    console.error("No skills found under skills/");
    process.exit(1);
  }

  let published = 0;
  let skipped = 0;
  const failures = [];

  for (const skill of skills) {
    const existing = checkPublication(runner, opts.owner, skill.slug, opts.version);
    if (existing) {
      console.log(`SKIP @${opts.owner}/${skill.slug}@${opts.version} (already ${existing.stage || "present"})`);
      skipped++;
      continue;
    }

    const args = [
      "skill",
      "publish",
      skill.relPath,
      "--slug",
      skill.slug,
      "--name",
      skill.name,
      "--owner",
      opts.owner,
      "--version",
      opts.version,
      "--source-repo",
      opts.repo,
      "--source-commit",
      opts.commit,
      "--source-ref",
      opts.ref,
      "--source-path",
      skill.relPath,
      "--changelog",
      `Release v${opts.version}`,
      "--json",
    ];
    if (opts.dryRun) args.push("--dry-run");

    let ok = false;
    let lastError = "";
    for (let attempt = 1; attempt <= opts.retries; attempt++) {
      if (!opts.dryRun && attempt > 1) {
        const retryCheck = checkPublication(runner, opts.owner, skill.slug, opts.version);
        if (retryCheck) {
          console.log(`OK   @${opts.owner}/${skill.slug}@${opts.version} (verified after retry, stage=${retryCheck.stage || "present"})`);
          ok = true;
          break;
        }
      }

      const res = runClawhub(runner, args);
      if (res.status === 0) {
        const parsed = extractJSON(res.stdout);
        const status = parsed?.status || (opts.dryRun ? "dry-run-ok" : "ok");
        console.log(`OK   @${opts.owner}/${skill.slug}@${opts.version} (${status})`);
        ok = true;
        break;
      }

      lastError = (res.stderr || res.stdout || "unknown error").trim();
      if (attempt < opts.retries) {
        console.warn(`::warning::ClawHub publish failed for ${skill.slug} (attempt ${attempt}/${opts.retries}); retrying in ${Math.round(opts.retryDelayMs / 1000)}s`);
        await sleep(opts.retryDelayMs);
      }
    }

    if (ok) {
      published++;
    } else {
      console.error(`FAIL @${opts.owner}/${skill.slug}@${opts.version}: ${lastError}`);
      failures.push(skill.slug);
    }
  }

  console.log(
    `ClawHub summary (@${opts.owner}, v${opts.version}, dryRun=${opts.dryRun}): published=${published}, skipped=${skipped}, failed=${failures.length}, total=${skills.length}`,
  );

  if (failures.length > 0) {
    console.error(`::error::ClawHub publish failed for ${failures.length} skill(s): ${failures.join(", ")}`);
    process.exit(1);
  }

  if (opts.dryRun) {
    appendSummary(`- **ClawHub**: dry-run passed for \`@${opts.owner}\` (${published} checked, ${skipped} already at \`${opts.version}\`)`);
  } else {
    appendSummary(`- **ClawHub**: \`@${opts.owner}\` at \`${opts.version}\` (${published} published, ${skipped} already present)`);
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
