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

// Lookup budgets. Before publishing, a few quick lookups ride out a flaky registry. After a publish
// (or a failed publish that may have landed), the registry and its CDN can take minutes to expose
// the new version and its attestation, so that check waits longer: 7 waits, about 2.6 minutes.
const QUICK = { attempts: 3, delayMs: attempt => (attempt - 1) * 1000 };
const AFTER_PUBLISH = { attempts: 8, delayMs: attempt => Math.min(5000 * 2 ** (attempt - 2), 30000) };
// Tests only: scales every wait (0 makes retries instant). Production leaves it unset.
const delayScale = Number(process.env.NPM_PUBLISH_CHECKED_DELAY_SCALE ?? 1);
if (!Number.isFinite(delayScale) || delayScale < 0) {
  console.error("NPM_PUBLISH_CHECKED_DELAY_SCALE must be a number >= 0");
  process.exit(2);
}

// Returns true when the registry has the version with this integrity and a provenance attestation,
// false when it is absent before publishing, and throws otherwise.
async function checkRegistry(spec, integrity, afterPublish) {
  const { attempts, delayMs } = afterPublish ? AFTER_PUBLISH : QUICK;
  let reason;
  for (let attempt = 1; attempt <= attempts; attempt++) {
    if (attempt > 1) {
      const wait = delayMs(attempt);
      console.error(`${spec}: ${reason}; lookup ${attempt}/${attempts} in ${wait / 1000}s`);
      await sleep(wait * delayScale);
    }
    let record;
    try {
      record = lookup(spec);
    } catch (error) {
      if (attempt === attempts) throw error;
      reason = error.message;
      continue;
    }
    if (record === null) {
      if (!afterPublish) return false;
      reason = "version not visible yet";
      if (attempt === attempts) throw new Error(`version still absent after publish (${attempts} lookups)`);
    } else {
      if (record.dist?.integrity !== integrity) throw new Error("SHA-512 integrity mismatch");
      if (record.dist.attestations?.provenance?.predicateType) return true;
      reason = "provenance attestation not visible yet";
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
  if (result.status !== 0) {
    // A publish can land even though npm reports a failure (for example a timeout after upload).
    // Count it as published only when the registry shows these exact bytes with provenance.
    const failure = `npm publish failed (${result.status ?? result.signal})`;
    console.error(`${pkg.spec}: ${failure}; checking whether the version landed anyway`);
    try {
      await checkRegistry(pkg.spec, integrity, true);
    } catch (error) {
      throw new Error(`${failure}; registry check: ${error.message}`);
    }
    console.error(`${pkg.spec}: the registry has this tarball with provenance despite the publish error`);
    return "published";
  }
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
