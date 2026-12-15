import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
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
