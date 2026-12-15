import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { meta, packages, tarballName } from "./packages.mjs";

test("the eight packages are in dependency order with npm pack filenames", () => {
  const platforms = ["darwin-arm64", "darwin-x64", "linux-x64", "linux-arm64", "win32-x64", "win32-arm64"];
  assert.deepEqual(packages.map(({ name, dir }) => [name, dir]), [
    ...platforms.map((key) => [`@wundergraph/skills-cli-${key}`, `packaging/npm/dist/${key}`]),
    ["@wundergraph/skills-cli", "packaging/npm/dist/cli"],
    ["@wundergraph/skills", "."],
  ]);
  assert.equal(tarballName(packages[0].name, "1.2.3"), "wundergraph-skills-cli-darwin-arm64-1.2.3.tgz");
});

test("imports preserve dist and the generator uses names from release metadata", (t) => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "npm-inventory-"));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const npm = path.join(root, "packaging/npm");
  const dist = path.join(npm, "dist");
  fs.mkdirSync(dist, { recursive: true });
  fs.writeFileSync(path.join(dist, "sentinel"), "keep");
  for (const file of ["packages.mjs", "generate-npm-packages.mjs"]) {
    fs.copyFileSync(new URL(file, import.meta.url), path.join(npm, file));
  }
  const fixture = { ...meta, npmCliPackage: "@test/tool", npmSkillsPackage: "@test/catalog" };
  fs.writeFileSync(path.join(root, "release-meta.json"), JSON.stringify(fixture));
  fs.mkdirSync(path.join(root, "skills"));
  for (const file of ["LICENSE", "README.md"]) fs.writeFileSync(path.join(root, file), "");

  const result = execFileSync(process.execPath, ["--input-type=module", "-e", `
    import { packages } from "./packages.mjs";
    import "./generate-npm-packages.mjs";
    console.log(JSON.stringify(packages));
  `], { cwd: npm, encoding: "utf8" });
  assert.deepEqual(fs.readdirSync(dist), ["sentinel"]);
  assert.equal(fs.readFileSync(path.join(dist, "sentinel"), "utf8"), "keep");
  const inventory = JSON.parse(result);
  assert.equal(inventory[0].name, "@test/tool-darwin-arm64");
  assert.equal(inventory.at(-1).name, "@test/catalog");

  execFileSync(process.execPath, ["packaging/npm/generate-npm-packages.mjs"], { cwd: root });
  for (const pkg of inventory.slice(0, -1)) {
    const manifest = JSON.parse(fs.readFileSync(path.join(root, pkg.dir, "package.json")));
    assert.equal(manifest.name, pkg.name);
    if (pkg.name === fixture.npmCliPackage) {
      assert.deepEqual(Object.keys(manifest.optionalDependencies), inventory.slice(0, -2).map(p => p.name));
    }
  }
});
