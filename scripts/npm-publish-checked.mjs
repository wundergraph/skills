#!/usr/bin/env node
// Run after npm-verify-tarballs.mjs on the downloaded release artifact.
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { setTimeout as sleep } from "node:timers/promises";
import { packages, tarballName } from "../packaging/npm/packages.mjs";

const [folder, version, ...extra] = process.argv.slice(2);
if (!folder || !version || extra.length) {
  console.error("Usage: node scripts/npm-publish-checked.mjs <folder> <version>");
  process.exit(2);
}

function lookup(spec) {
  const result = spawnSync("npm", [
    "view", spec, "version", "dist", "--json", "--fetch-retries=0", "--fetch-timeout=15000",
  ], { cwd: folder, encoding: "utf8", timeout: 20000 });
  if (result.error) throw result.error;
  if (result.status !== 0) {
    // Only npm's structured E404 authorizes publishing. A network error or
    // diagnostic containing "404" must never be treated as an absent version.
    const code = JSON.parse(result.stdout.trim() || result.stderr).error?.code;
    if (code === "E404") return null;
    throw new Error(`npm view failed (${code ?? result.status})`);
  }
  const record = JSON.parse(result.stdout);
  if (record.version !== version) throw new Error("npm view returned an unexpected version");
  return record;
}

async function checkRegistry(spec, integrity, afterPublish) {
  const attempts = 3;
  for (let attempt = 1; attempt <= attempts; attempt++) {
    // The registry can be unavailable or slow to expose a new version or attestation.
    if (attempt > 1) await sleep((attempt - 1) * 1000);
    let record;
    try {
      record = lookup(spec);
    } catch (error) {
      if (attempt === attempts) throw error;
      continue;
    }
    if (record === null) {
      if (!afterPublish) return false;
      if (attempt === attempts) throw new Error("version still absent after publish");
    } else {
      if (record.dist?.integrity !== integrity) throw new Error("SHA-512 integrity mismatch");
      if (record.dist.attestations?.provenance?.predicateType) return true;
      if (!afterPublish || attempt === attempts) throw new Error("missing provenance attestation");
    }
  }
}

async function publish(pkg) {
  const filename = tarballName(pkg.name, version);
  const bytes = fs.readFileSync(path.join(folder, filename));
  const integrity = "sha512-" + createHash("sha512").update(bytes).digest("base64");
  if (await checkRegistry(pkg.spec, integrity, false)) return "already published";

  const result = spawnSync("npm", ["publish", `./${filename}`, "--access", "public"], {
    cwd: folder, stdio: "inherit",
  });
  if (result.error) throw result.error;
  if (result.status !== 0) throw new Error(`npm publish failed (${result.status ?? result.signal})`);
  await checkRegistry(pkg.spec, integrity, true);
  return "published";
}

const outcomes = packages.map(({ name }) => ({ name, spec: `${name}@${version}`, status: "not attempted" }));
for (const pkg of outcomes) {
  try {
    pkg.status = await publish(pkg);
  } catch (error) {
    pkg.status = "failed";
    console.error(`${pkg.spec}: ${error.message}`);
    process.exitCode = 1;
    break;
  }
}
const summary = ["### npm release", ...outcomes.map(pkg => `- \`${pkg.spec}\` — ${pkg.status}`)].join("\n");
console.log(summary);
if (process.env.GITHUB_STEP_SUMMARY) fs.appendFileSync(process.env.GITHUB_STEP_SUMMARY, summary + "\n");
