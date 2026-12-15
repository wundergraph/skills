import fs from "node:fs";

export const meta = JSON.parse(fs.readFileSync(new URL("../../release-meta.json", import.meta.url), "utf8"));
export const repositoryUrl = `git+${meta.repositoryUrl}.git`;

const PLATFORMS = [
  { pkg: "darwin-arm64", os: "darwin", cpu: "arm64", goos: "darwin", goarch: "arm64", bin: "wg-skills" },
  { pkg: "darwin-x64", os: "darwin", cpu: "x64", goos: "darwin", goarch: "amd64", bin: "wg-skills" },
  { pkg: "linux-x64", os: "linux", cpu: "x64", goos: "linux", goarch: "amd64", bin: "wg-skills" },
  { pkg: "linux-arm64", os: "linux", cpu: "arm64", goos: "linux", goarch: "arm64", bin: "wg-skills" },
  { pkg: "win32-x64", os: "win32", cpu: "x64", goos: "windows", goarch: "amd64", bin: "wg-skills.exe" },
  { pkg: "win32-arm64", os: "win32", cpu: "arm64", goos: "windows", goarch: "arm64", bin: "wg-skills.exe" },
];

const dist = "packaging/npm/dist";
export const platformPackages = PLATFORMS.map((platform) => ({
  name: `${meta.npmCliPackage}-${platform.pkg}`,
  dir: `${dist}/${platform.pkg}`,
  bin: platform.bin,
  platform,
}));
export const cliPackage = { name: meta.npmCliPackage, dir: `${dist}/cli`, bin: "wg-skills.mjs" };

// Publish dependencies before their consumers.
export const packages = [...platformPackages, cliPackage, { name: meta.npmSkillsPackage, dir: "." }];

export function tarballName(name, version) {
  return `${name.replace(/^@/, "").replace("/", "-")}-${version}.tgz`;
}
