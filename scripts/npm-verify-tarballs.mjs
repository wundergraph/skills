#!/usr/bin/env node
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { packages, repositoryUrl, tarballName } from "../packaging/npm/packages.mjs";

function inspectTarball(file, pkg, version, expectedRepository) {
  // Read members on stdout only. Never unpack the artifact into the workspace.
  const entries = execFileSync("tar", ["-tzf", file], { encoding: "utf8" }).split("\n");
  function member(name, maxBuffer) {
    if (entries.filter(entry => entry === name).length !== 1) {
      throw new Error(`${file} must contain exactly one ${name}`);
    }
    const data = execFileSync("tar", ["-xOzf", file, name], { maxBuffer });
    if (!data.length) throw new Error(`${file} has an empty ${name}`);
    return data;
  }

  const manifest = JSON.parse(member("package/package.json", 1024 * 1024));
  if (manifest.name !== pkg.name) throw new Error(`${file} expected package name ${pkg.name}`);
  if (manifest.version !== version) throw new Error(`${file} expected version ${version}`);
  if (manifest.repository?.url !== expectedRepository) {
    throw new Error(`${file} expected repository.url ${expectedRepository}`);
  }
  if (pkg.bin) member(`package/bin/${pkg.bin}`, 128 * 1024 * 1024);
}

export function verifyTarballs(folder, inventory, version, expectedRepository, { writeChecksums = false } = {}) {
  const expected = new Map(inventory.map(pkg => [tarballName(pkg.name, version), pkg]));
  if (expected.size !== inventory.length) throw new Error("Duplicate tarball in inventory");
  const sumsFile = path.join(folder, "SHA256SUMS");
  const missing = new Set(expected.keys());
  if (!writeChecksums) missing.add("SHA256SUMS");
  for (const entry of fs.readdirSync(folder, { withFileTypes: true })) {
    if (!entry.isFile() || !missing.delete(entry.name)) throw new Error(`Unexpected file ${entry.name}`);
  }
  if (missing.size) throw new Error(`Missing files: ${[...missing].join(", ")}`);

  const hashes = new Map();
  for (const [filename, pkg] of expected) {
    const file = path.join(folder, filename);
    inspectTarball(file, pkg, version, expectedRepository);
    hashes.set(filename, createHash("sha256").update(fs.readFileSync(file)).digest("hex"));
  }
  if (writeChecksums) {
    const lines = [...hashes].map(([name, hash]) => `${hash}  ${name}\n`);
    fs.writeFileSync(sumsFile, lines.join(""), { flag: "wx" });
    return;
  }

  // sha256sum -c alone accepts a partial or duplicated list.
  const lines = fs.readFileSync(sumsFile, "utf8").replace(/\n$/, "").split("\n");
  for (const line of lines) {
    const match = /^([a-f0-9]{64}) [ *](.+)$/.exec(line);
    if (!match || hashes.get(match[2]) !== match[1]) throw new Error(`Invalid SHA256SUMS line: ${line}`);
    hashes.delete(match[2]);
  }
  if (hashes.size) throw new Error(`SHA256SUMS missing ${[...hashes.keys()].join(", ")}`);
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const [folder, version, option, ...extra] = process.argv.slice(2);
  if (!folder || !version || (option !== undefined && option !== "--write-checksums") || extra.length) {
    console.error("Usage: node scripts/npm-verify-tarballs.mjs <folder> <version> [--write-checksums]");
    process.exit(2);
  }
  verifyTarballs(folder, packages, version, repositoryUrl, { writeChecksums: option === "--write-checksums" });
  console.log(`Verified ${packages.length} npm tarballs for ${version}`);
}
