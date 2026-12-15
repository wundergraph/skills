import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const script = fileURLToPath(new URL("./check-release-workflow.sh", import.meta.url));
const workflows = fileURLToPath(new URL("../.github/workflows/", import.meta.url));

// Copies the real workflows, applies a yq edit to release.yml, and runs the check on the copy.
function check(edit) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "release-workflow-"));
  try {
    for (const file of fs.readdirSync(workflows)) fs.copyFileSync(path.join(workflows, file), path.join(dir, file));
    if (edit) execFileSync("yq", ["-i", edit, path.join(dir, "release.yml")]);
    return spawnSync("bash", [script, dir], { encoding: "utf8" });
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

test("the real workflows pass", () => {
  const result = check();
  assert.equal(result.status, 0, result.stderr);
});

// Sets the args of release.yml's snapshot GoReleaser step.
function goreleaserArgs(args) {
  return `(.jobs.release.steps[] | select(.name == "Run GoReleaser (snapshot dry-run)") | .with.args) = "${args}"`;
}

test("valid GoReleaser --skip keys pass in either flag form", () => {
  for (const args of ["release --snapshot --clean --skip=publish,homebrew,scoop", "release --snapshot --clean --skip homebrew --skip=scoop"]) {
    const result = check(goreleaserArgs(args));
    assert.equal(result.status, 0, result.stderr);
  }
});

const bad = {
  "workflow-level id-token": '.permissions["id-token"] = "write"',
  "workflow-level write-all": '.permissions = "write-all"',
  "id-token on release": '.jobs.release.permissions["id-token"] = "write"',
  "id-token on verify-npm-artifact": '.jobs["verify-npm-artifact"].permissions["id-token"] = "write"',
  "publish-npm without id-token": 'del(.jobs["publish-npm"].permissions["id-token"])',
  "publish-npm with contents: write": '.jobs["publish-npm"].permissions.contents = "write"',
  "publish-npm with write-all": '.jobs["publish-npm"].permissions = "write-all"',
  "publish-npm without environment": 'del(.jobs["publish-npm"].environment)',
  "publish-npm in another environment": '.jobs["publish-npm"].environment = "staging"',
  "publish-npm that runs in dry runs": ".jobs[\"publish-npm\"].if = \"${{ needs.plan-release.outputs.should_release == 'true' }}\"",
  "publish-npm with a secret": '.jobs["publish-npm"].steps[0].env.TOKEN = "${{ secrets.ANY }}"',
  "verify-npm-artifact in real runs": 'del(.jobs["verify-npm-artifact"].if)',
  "verify-npm-artifact with extra permissions": '.jobs["verify-npm-artifact"].permissions.actions = "write"',
  "registry-url on setup-node": '.jobs.release.steps[2].with["registry-url"] = "https://registry.npmjs.org"',
  "NODE_AUTH_TOKEN": '.jobs.release.env.NODE_AUTH_TOKEN = "x"',
  "NPM_TOKEN": '.jobs.release.env.X = "${{ secrets.NPM_TOKEN }}"',
  "NPM_OIDC_ENABLED": '.jobs.release.env.X = "${{ vars.NPM_OIDC_ENABLED }}"',
};

for (const [name, edit] of Object.entries(bad)) {
  test(`rejects ${name}`, () => {
    const result = check(edit);
    assert.notEqual(result.status, 0, result.stdout);
  });
}

// GoReleaser v2 rejects these before building, so a dry run would never produce npm-tarballs.
for (const [name, args] of Object.entries({
  "--skip=homebrew_casks": "release --snapshot --clean --skip=homebrew_casks,scoop",
  "--skip=scoops": "release --snapshot --clean --skip=homebrew,scoops",
  "--skip with a space": "release --snapshot --clean --skip homebrew_casks",
  "a second --skip flag": "release --snapshot --clean --skip=homebrew --skip=brews",
  "--skip with no keys": "release --snapshot --clean --skip=",
})) {
  test(`rejects GoReleaser ${name}`, () => {
    const result = check(goreleaserArgs(args));
    assert.notEqual(result.status, 0, result.stdout);
    assert.match(result.stderr, /not a GoReleaser v2 release skip key|--skip has no keys/);
  });
}
