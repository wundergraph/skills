import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const script = fileURLToPath(new URL("./release-guard.sh", import.meta.url));

function guard(env) {
  return spawnSync("bash", [script], { env: { PATH: process.env.PATH, ...env }, encoding: "utf8" });
}

const fixtures = [
  { name: "real release on main", env: { VERSION: "1.0.2", DRY_RUN: "false", GITHUB_REF: "refs/heads/main" }, ok: true },
  { name: "push on main without DRY_RUN", env: { VERSION: "1.0.2", GITHUB_REF: "refs/heads/main" }, ok: true },
  { name: "dry run on a branch", env: { VERSION: "1.0.2", DRY_RUN: "true", GITHUB_REF: "refs/heads/feature" }, ok: true },
  { name: "real dispatch on a branch", env: { VERSION: "1.0.2", DRY_RUN: "false", GITHUB_REF: "refs/heads/feature" }, ok: false },
  { name: "real dispatch on a tag", env: { VERSION: "1.0.2", DRY_RUN: "false", GITHUB_REF: "refs/tags/v1.0.2" }, ok: false },
  { name: "unset DRY_RUN on a branch", env: { VERSION: "1.0.2", GITHUB_REF: "refs/heads/feature" }, ok: false },
  { name: "odd DRY_RUN value on a branch", env: { VERSION: "1.0.2", DRY_RUN: "yes", GITHUB_REF: "refs/heads/feature" }, ok: false },
  { name: "prerelease on main", env: { VERSION: "1.1.0-rc.1", DRY_RUN: "false", GITHUB_REF: "refs/heads/main" }, ok: false },
  { name: "prerelease in a dry run", env: { VERSION: "1.1.0-rc.1", DRY_RUN: "true", GITHUB_REF: "refs/heads/feature" }, ok: false },
  { name: "build metadata", env: { VERSION: "1.0.2+build.1", DRY_RUN: "false", GITHUB_REF: "refs/heads/main" }, ok: false },
  { name: "leading zero", env: { VERSION: "01.0.2", DRY_RUN: "false", GITHUB_REF: "refs/heads/main" }, ok: false },
  { name: "trailing newline", env: { VERSION: "1.0.2\n", DRY_RUN: "false", GITHUB_REF: "refs/heads/main" }, ok: false },
  { name: "missing version", env: { DRY_RUN: "true", GITHUB_REF: "refs/heads/main" }, ok: false },
  { name: "missing ref", env: { VERSION: "1.0.2", DRY_RUN: "true" }, ok: false },
];

for (const { name, env, ok } of fixtures) {
  test(`release guard: ${name}`, () => {
    const result = guard(env);
    assert.equal(result.status === 0, ok, result.stderr || result.stdout);
  });
}

// Runs plan-release's actual check step (read from release.yml) against a fixture release-meta.json,
// so the version extraction is tested as the workflow runs it, not with a pre-stripped value.
const repo = fileURLToPath(new URL("../", import.meta.url));
const checkStep = execFileSync("yq", [
  '.jobs["plan-release"].steps[] | select(.id == "check") | .run',
  path.join(repo, ".github/workflows/release.yml"),
], { encoding: "utf8" });

function planRelease(t, version, env) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "plan-release-"));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  fs.mkdirSync(path.join(dir, "scripts"));
  for (const file of ["release-version.mjs", "release-guard.sh"]) {
    fs.copyFileSync(path.join(repo, "scripts", file), path.join(dir, "scripts", file));
  }
  const meta = { name: "fixture" };
  if (version !== undefined) meta.version = version;
  fs.writeFileSync(path.join(dir, "release-meta.json"), JSON.stringify(meta, null, 2));
  const output = path.join(dir, "output");
  const summary = path.join(dir, "summary");
  fs.writeFileSync(output, "");
  const result = spawnSync("bash", ["-e", "-c", checkStep], {
    cwd: dir, encoding: "utf8",
    env: { PATH: process.env.PATH, GITHUB_OUTPUT: output, GITHUB_STEP_SUMMARY: summary, ...env },
  });
  return { ...result, output: fs.readFileSync(output, "utf8") };
}

const dryRun = { DRY_RUN: "true", GITHUB_REF: "refs/heads/feature" };
const realOnMain = { DRY_RUN: "false", GITHUB_REF: "refs/heads/main" };

test("plan-release step: a stable version passes and is written to the outputs", t => {
  const result = planRelease(t, "1.0.2", dryRun);
  assert.equal(result.status, 0, result.stderr);
  assert.match(result.output, /^version=1\.0\.2\ntag=v1\.0\.2\ndry_run=true\nshould_release=true\n$/);
});

for (const [name, version] of [
  ["trailing newline", "1.0.2\n"],
  ["trailing newlines", "1.0.2\n\n"],
  ["trailing carriage return", "1.0.2\r"],
  ["trailing space", "1.0.2 "],
  ["leading space", " 1.0.2"],
  ["leading tab", "\t1.0.2"],
  ["prerelease", "1.1.0-rc.1"],
  ["number", 102],
  ["missing version", undefined],
]) {
  for (const [mode, env] of [["dry run", dryRun], ["real run on main", realOnMain]]) {
    test(`plan-release step: ${name} fails before any output (${mode})`, t => {
      const result = planRelease(t, version, env);
      assert.notEqual(result.status, 0, result.stdout);
      assert.equal(result.output, "");
    });
  }
}
