#!/usr/bin/env node
// Prints release-meta.json's version for plan-release. Validates the raw JSON string, because a
// shell $(...) strips trailing newlines and would turn "1.0.2\n" into a valid-looking 1.0.2.
// Usage: node scripts/release-version.mjs [release-meta.json]
import fs from "node:fs";

const file = process.argv[2] ?? "release-meta.json";
const { version } = JSON.parse(fs.readFileSync(file, "utf8"));
// Stable X.Y.Z only. In JavaScript, $ without the m flag matches only at the very end of the string.
if (typeof version !== "string" || !/^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$/.test(version)) {
  console.error(`::error::${file} version ${JSON.stringify(version)} is not a stable X.Y.Z version. Prereleases are not released.`);
  process.exit(1);
}
process.stdout.write(version);
