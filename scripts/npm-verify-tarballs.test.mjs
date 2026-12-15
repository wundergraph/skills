import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, test } from "node:test";
import { fileURLToPath } from "node:url";
import { meta, packages, repositoryUrl, tarballName } from "../packaging/npm/packages.mjs";
import { verifyTarballs } from "./npm-verify-tarballs.mjs";

const root = fs.mkdtempSync(path.join(os.tmpdir(), "npm-verify-"));
after(() => fs.rmSync(root, { recursive: true, force: true }));
const valid = path.join(root, "valid");
fs.mkdirSync(valid);
const filename = pkg => tarballName(pkg.name, meta.version);
const verify = dir => verifyTarballs(dir, packages, meta.version, repositoryUrl);

function pack(dir, pkg, fields = {}, withBin = true) {
  const src = fs.mkdtempSync(path.join(root, "src-"));
  fs.mkdirSync(path.join(src, "package/bin"), { recursive: true });
  const manifest = { name: pkg.name, version: meta.version, repository: { url: repositoryUrl }, ...fields };
  fs.writeFileSync(path.join(src, "package/package.json"), JSON.stringify(manifest));
  if (pkg.bin && withBin) fs.writeFileSync(path.join(src, "package/bin", pkg.bin), "binary");
  execFileSync("tar", ["-czf", path.join(dir, filename(pkg)), "-C", src, "package"]);
}

function checksums(dir) {
  const lines = packages.map(pkg => {
    const bytes = fs.readFileSync(path.join(dir, filename(pkg)));
    return `${createHash("sha256").update(bytes).digest("hex")}  ${filename(pkg)}\n`;
  });
  fs.writeFileSync(path.join(dir, "SHA256SUMS"), lines.join(""));
}

for (const pkg of packages) pack(valid, pkg);
checksums(valid);

function fixture() {
  const dir = fs.mkdtempSync(path.join(root, "case-"));
  fs.cpSync(valid, dir, { recursive: true });
  return dir;
}

test("all eight tarballs pass and the CLI writes compatible SHA256SUMS", () => {
  verify(valid);
  const dir = fixture();
  fs.unlinkSync(path.join(dir, "SHA256SUMS"));
  const script = fileURLToPath(new URL("./npm-verify-tarballs.mjs", import.meta.url));
  execFileSync(process.execPath, [script, dir, meta.version, "--write-checksums"]);
  execFileSync(process.execPath, [script, dir, meta.version]);
  assert.equal(fs.readFileSync(path.join(dir, "SHA256SUMS"), "utf8"), fs.readFileSync(path.join(valid, "SHA256SUMS"), "utf8"));
});

test("rejects a missing tarball even with its checksum removed", () => {
  const dir = fixture();
  fs.unlinkSync(path.join(dir, filename(packages[0])));
  const sums = path.join(dir, "SHA256SUMS");
  fs.writeFileSync(sums, fs.readFileSync(sums, "utf8").split("\n").slice(1).join("\n"));
  assert.throws(() => verify(dir), /Missing files/);
});

test("rejects an extra tarball", () => {
  const dir = fixture();
  fs.copyFileSync(path.join(dir, filename(packages[0])), path.join(dir, "extra.tgz"));
  assert.throws(() => verify(dir), /Unexpected file/);
});

test("rejects a renamed tarball", () => {
  const dir = fixture();
  fs.renameSync(path.join(dir, filename(packages[0])), path.join(dir, "renamed.tgz"));
  assert.throws(() => verify(dir), /Unexpected file/);
});

test("rejects a duplicate package under another expected filename with a correct checksum", () => {
  const dir = fixture();
  fs.copyFileSync(path.join(dir, filename(packages[0])), path.join(dir, filename(packages[1])));
  checksums(dir);
  assert.throws(() => verify(dir), /expected package name/);
});

for (const [label, pkg, fields, bin, reason] of [
  ["wrong version", packages[0], { version: "0.0.0" }, true, /expected version/],
  ["wrong repository", packages.at(-1), { repository: { url: "wrong" } }, true, /repository.url/],
  ["missing native binary", packages[0], {}, false, /package\/bin\/wg-skills/],
  ["missing Windows binary", packages[4], {}, false, /wg-skills.exe/],
  ["missing CLI shim", packages.at(-2), {}, false, /wg-skills.mjs/],
]) {
  test(`rejects ${label} even with a correct checksum`, () => {
    const dir = fixture();
    pack(dir, pkg, fields, bin);
    checksums(dir);
    assert.throws(() => verify(dir), reason);
  });
}

for (const [label, change] of [
  ["malformed", text => text.slice(1)],
  ["incorrect", text => "0".repeat(64) + text.slice(64)],
  ["duplicate", text => text + text.split("\n")[0] + "\n"],
  ["missing", text => text.split("\n").slice(1).join("\n")],
]) {
  test(`rejects a ${label} SHA256SUMS line`, () => {
    const dir = fixture();
    const sums = path.join(dir, "SHA256SUMS");
    fs.writeFileSync(sums, change(fs.readFileSync(sums, "utf8")));
    assert.throws(() => verify(dir), /SHA256SUMS/);
  });
}
