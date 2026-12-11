#!/usr/bin/env node
/**
 * Bumps release-meta.json version and regenerates all 26 manifests, skill wrappers,
 * well-known discovery digests, and installers in lockstep.
 *
 * Usage:
 *   node tooling/bump-version.mjs <semver> [--min-cli <semver>]
 *   npm run release:bump -- 1.0.1
 */
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";

const ROOT = process.cwd();
const args = process.argv.slice(2);
const nextVersion = args[0];

if (!nextVersion || !/^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/.test(nextVersion)) {
  console.error("Usage: npm run release:bump -- <semver> [--min-cli <semver>]");
  process.exit(2);
}

const minIdx = args.indexOf("--min-cli");
const nextMinCli = minIdx >= 0 ? args[minIdx + 1] : null;
if (nextMinCli && !/^\d+\.\d+\.\d+$/.test(nextMinCli)) {
  console.error("Invalid --min-cli semver:", nextMinCli);
  process.exit(2);
}

const metaPath = path.join(ROOT, "release-meta.json");
const meta = JSON.parse(fs.readFileSync(metaPath, "utf8"));
const prevVersion = meta.version;
meta.version = nextVersion;
if (nextMinCli) meta.minCliVersion = nextMinCli;

fs.writeFileSync(metaPath, JSON.stringify(meta, null, 2) + "\n", "utf8");
execFileSync("node", ["tooling/generate-manifests.mjs"], { cwd: ROOT, stdio: "inherit" });
console.log(`Bumped version ${prevVersion} -> ${nextVersion}. Commit and merge to main to auto-publish v${nextVersion}.`);
