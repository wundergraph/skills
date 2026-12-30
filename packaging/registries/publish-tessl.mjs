#!/usr/bin/env node
/**
 * Idempotent CI publisher for the Tessl Registry (wundergraph/wundergraph).
 *
 * - Lints the local plugin manifest & skills first.
 * - Checks whether `wundergraph/wundergraph@<version>` already exists; if so,
 *   skips cleanly so workflow re-runs after partial failures are safe.
 * - Retries transient network/registry failures up to `--retries` times.
 *
 * Usage:
 *   node packaging/registries/publish-tessl.mjs [--dry-run] [--version <semver>] [--workspace wundergraph]
 */
import { spawnSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";

const ROOT = process.cwd();
const meta = JSON.parse(fs.readFileSync(path.join(ROOT, "release-meta.json"), "utf8"));

function parseArgs(argv) {
  const opts = {
    version: meta.version,
    workspace: "wundergraph",
    plugin: "wundergraph",
    tesslBin: process.env.TESSL_BIN || "tessl",
    dryRun: false,
    retries: 3,
    retryDelayMs: 20_000,
  };
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a === "--dry-run") opts.dryRun = true;
    else if (a === "--version" && argv[i + 1]) opts.version = argv[++i];
    else if (a === "--workspace" && argv[i + 1]) opts.workspace = argv[++i];
    else if (a === "--plugin" && argv[i + 1]) opts.plugin = argv[++i];
    else if (a === "--tessl-bin" && argv[i + 1]) opts.tesslBin = argv[++i];
    else if (a === "--retries" && argv[i + 1]) opts.retries = Math.max(1, Number(argv[++i]) || 3);
    else if (a === "--retry-delay-ms" && argv[i + 1]) opts.retryDelayMs = Math.max(0, Number(argv[++i]) || 20_000);
    else {
      console.error(`Unknown argument: ${a}`);
      process.exit(2);
    }
  }
  return opts;
}

function run(bin, args) {
  const res = spawnSync(bin, args, {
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

function isAlreadyPublished(opts, ref) {
  const info = run(opts.tesslBin, ["plugin", "info", "--json", ref]);
  if (info.status !== 0) return false;
  const parsed = extractJSON(info.stdout) || extractJSON(info.stderr);
  return parsed?.version?.version === opts.version;
}

function appendSummary(line) {
  const summaryPath = process.env.GITHUB_STEP_SUMMARY;
  if (summaryPath) {
    fs.appendFileSync(summaryPath, `${line}\n`, "utf8");
  }
}

async function main() {
  const opts = parseArgs(process.argv.slice(2));
  const ref = `${opts.workspace}/${opts.plugin}@${opts.version}`;

  // 0. Verify authentication (ensures dry-runs catch invalid/expired TESSL_TOKEN).
  const whoami = run(opts.tesslBin, ["whoami"]);
  if (whoami.status !== 0) {
    console.error("Tessl authentication check failed. Ensure TESSL_TOKEN is valid.");
    if (whoami.stderr) process.stderr.write(whoami.stderr);
    process.exit(whoami.status);
  }
  console.log((whoami.stdout || "").trim().split(/\r?\n/)[0] || "Tessl authenticated");

  // 1. Validate local plugin structure before touching the registry.
  console.log(`Linting Tessl plugin package for ${ref}...`);
  const lint = run(opts.tesslBin, ["plugin", "lint", "."]);
  if (lint.stdout) process.stdout.write(lint.stdout);
  if (lint.stderr) process.stderr.write(lint.stderr);
  if (lint.status !== 0) {
    console.error("Tessl plugin lint failed.");
    process.exit(lint.status);
  }

  // 2. Idempotency check against the registry.
  if (isAlreadyPublished(opts, ref)) {
    const msg = opts.dryRun
      ? `Already published on Tessl: ${ref} (dry-run verified; release would skip)`
      : `Already published on Tessl: ${ref} — skipping`;
    console.log(msg);
    appendSummary(`- **Tessl**: \`${ref}\` already published (skipped)`);
    return;
  }

  // 3. Dry-run pre-publish check.
  if (opts.dryRun) {
    console.log(`Running Tessl dry-run publish for ${ref}...`);
    const dry = run(opts.tesslBin, [
      "plugin",
      "publish",
      "--dry-run",
      "--skip-evals",
      "--workspace",
      opts.workspace,
      ".",
    ]);
    if (dry.stdout) process.stdout.write(dry.stdout);
    if (dry.stderr) process.stderr.write(dry.stderr);
    if (dry.status !== 0) {
      console.error(`Tessl dry-run publish failed for ${ref}.`);
      process.exit(dry.status);
    }
    appendSummary(`- **Tessl**: dry-run passed for \`${ref}\``);
    return;
  }

  // 4. Publish with bounded retries.
  for (let attempt = 1; attempt <= opts.retries; attempt++) {
    if (attempt > 1 && isAlreadyPublished(opts, ref)) {
      console.log(`Published on previous attempt: ${ref}`);
      appendSummary(`- **Tessl**: \`${ref}\` published to https://tessl.io/registry/${opts.workspace}/${opts.plugin}/${opts.version}`);
      return;
    }

    console.log(`Publishing ${ref} to Tessl (attempt ${attempt}/${opts.retries})...`);
    const pub = run(opts.tesslBin, [
      "plugin",
      "publish",
      "--skip-evals",
      "--workspace",
      opts.workspace,
      ".",
    ]);
    if (pub.stdout) process.stdout.write(pub.stdout);
    if (pub.stderr) process.stderr.write(pub.stderr);

    if (pub.status === 0) {
      appendSummary(`- **Tessl**: \`${ref}\` published to https://tessl.io/registry/${opts.workspace}/${opts.plugin}/${opts.version}`);
      return;
    }

    if (attempt < opts.retries) {
      console.warn(`::warning::Tessl publish attempt ${attempt} failed; retrying in ${Math.round(opts.retryDelayMs / 1000)}s`);
      await sleep(opts.retryDelayMs);
    }
  }

  console.error(`::error::Tessl publish failed for ${ref} after ${opts.retries} attempts`);
  process.exit(1);
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
