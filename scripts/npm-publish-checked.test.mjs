import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { packages, tarballName } from "../packaging/npm/packages.mjs";

const version = "1.2.3";
const specs = packages.map(pkg => `${pkg.name}@${version}`);
const files = packages.map(pkg => tarballName(pkg.name, version));
const script = fileURLToPath(new URL("./npm-publish-checked.mjs", import.meta.url));

// This function runs as a standalone executable in a PATH containing only the fake.
function fakeNpm() {
  const fs = require("node:fs");
  const assert = require("node:assert/strict");
  const state = JSON.parse(fs.readFileSync("registry.json"));
  const [command, arg, ...options] = process.argv.slice(2);
  const index = command === "view" ? state.specs.indexOf(arg) : state.files.indexOf(arg.slice(2));
  assert.ok(index >= 0);
  state.log.push([command, index]);
  function save() {
    fs.writeFileSync("registry.json", JSON.stringify(state));
  }
  save();
  if (command === "publish") {
    assert.equal(arg, "./" + state.files[index]);
    assert.deepEqual(options, ["--access", "public"]);
    if (index === state.failAt) process.exit(1);
    assert.ok(!state.published.includes(index));
    state.published.push(index);
    save();
    process.exit(0);
  }

  assert.equal(command, "view");
  assert.deepEqual(options.slice(0, 3), ["version", "dist", "--json"]);
  function error(code) {
    console.log(JSON.stringify({ error: { code, detail: "registry diagnostic 404" } }));
    process.exit(1);
  }
  if (state.lookupError) error(state.lookupError);
  if (!state.published.includes(index) || state.alwaysAbsent) error("E404");
  const dist = { integrity: state.mismatch ? "sha512-wrong" : state.integrities[index] };
  if (!state.noProof) dist.attestations = { provenance: { predicateType: "https://slsa.dev/provenance/v1" } };
  console.log(JSON.stringify({ version: state.version, dist }));
}

function fixture(t) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "npm-publish-"));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const bin = path.join(dir, "bin");
  fs.mkdirSync(bin);
  fs.writeFileSync(path.join(bin, "npm"), `#!${process.execPath}\n(${fakeNpm.toString()})();\n`, { mode: 0o755 });
  const registry = path.join(dir, "registry.json");
  const summary = path.join(dir, "summary");
  const integrities = files.map(file => {
    const bytes = Buffer.from("fixture " + file);
    fs.writeFileSync(path.join(dir, file), bytes);
    return "sha512-" + createHash("sha512").update(bytes).digest("base64");
  });
  let published = [];
  return (settings = {}) => {
    fs.writeFileSync(registry, JSON.stringify({ version, specs, files, integrities, published, log: [], ...settings }));
    fs.writeFileSync(summary, "");
    const result = spawnSync(process.execPath, [script, dir, version], {
      env: { PATH: bin, GITHUB_STEP_SUMMARY: summary }, encoding: "utf8",
    });
    assert.ifError(result.error);
    const state = JSON.parse(fs.readFileSync(registry));
    published = state.published;
    const rows = fs.readFileSync(summary, "utf8").trim().split("\n").slice(1);
    assert.equal(rows.length, specs.length, result.stderr);
    rows.forEach((row, i) => assert.ok(row.includes(specs[i])));
    return { ...result, rows, log: state.log };
  };
}

test("404 publishes in order, verifies each upload, and skips matching versions on rerun", t => {
  const run = fixture(t);
  const first = run();
  assert.equal(first.status, 0, first.stderr);
  assert.deepEqual(first.log, specs.flatMap((_, i) => [["view", i], ["publish", i], ["view", i]]));
  assert.ok(first.rows.every(row => row.endsWith("— published")));
  const rerun = run();
  assert.equal(rerun.status, 0, rerun.stderr);
  assert.deepEqual(rerun.log, specs.map((_, i) => ["view", i]));
  assert.ok(rerun.rows.every(row => row.endsWith("already published")));
});

test("failure on package three stops the release and a rerun publishes only three through eight", t => {
  const run = fixture(t);
  const first = run({ failAt: 2 });
  assert.equal(first.status, 1);
  assert.match(first.stderr, /npm publish failed/);
  assert.deepEqual(first.log.slice(6), [["view", 2], ["publish", 2]]);
  assert.ok(first.rows[2].endsWith("failed"));
  assert.ok(first.rows.slice(3).every(row => row.endsWith("not attempted")));
  const rerun = run();
  assert.equal(rerun.status, 0, rerun.stderr);
  assert.deepEqual(rerun.log.filter(([cmd]) => cmd === "publish"), [2, 3, 4, 5, 6, 7].map(i => ["publish", i]));
});

test("lookup errors exhaust bounded retries without publishing", t => {
  const result = fixture(t)({ lookupError: "E503" });
  assert.equal(result.status, 1);
  assert.match(result.stderr, /E503/);
  assert.deepEqual(result.log, [["view", 0], ["view", 0], ["view", 0]]);
});

for (const [label, settings, reason] of [
  ["integrity mismatch", { mismatch: true }, /integrity mismatch/],
  ["missing provenance", { noProof: true }, /missing provenance/],
]) {
  test(`an existing version with ${label} blocks publication`, t => {
    const result = fixture(t)({ published: [0], ...settings });
    assert.equal(result.status, 1);
    assert.match(result.stderr, reason);
    assert.deepEqual(result.log, [["view", 0]]);
  });

  test(`${label} after publishing stops before package two`, t => {
    const result = fixture(t)(settings);
    assert.equal(result.status, 1);
    assert.match(result.stderr, reason);
    assert.deepEqual(result.log.slice(0, 3), [["view", 0], ["publish", 0], ["view", 0]]);
    assert.ok(result.log.slice(3).every(([cmd, i]) => cmd === "view" && i === 0));
  });
}

test("post-publish 404s never trigger a second publish", t => {
  const result = fixture(t)({ alwaysAbsent: true });
  assert.equal(result.status, 1);
  assert.match(result.stderr, /still absent/);
  assert.deepEqual(result.log, [["view", 0], ["publish", 0], ["view", 0], ["view", 0], ["view", 0]]);
});
