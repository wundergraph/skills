#!/usr/bin/env node
/**
 * Generates npm v12-safe packaging (zero postinstall scripts!) for @wundergraph/skills-cli
 * using per-platform optionalDependencies + tiny runtime bin shim + bundled skills/.
 *
 * Pass `--binaries-dir <goreleaser-dist-dir>` (and optionally `--require-binaries`)
 * to populate every platform package's `bin/` directory from GoReleaser outputs.
 * Because `wg-skills` is built with `CGO_ENABLED=0` (fully static), Linux packages omit
 * `libc` restrictions so both glibc and musl/Alpine (x64 & arm64) install cleanly.
 */
import fs from "node:fs";
import path from "node:path";

const ROOT = process.cwd();
const meta = JSON.parse(fs.readFileSync(path.join(ROOT, "release-meta.json"), "utf8"));
const outBase = path.join(ROOT, "packaging", "npm", "dist");

function parseArgs(argv) {
  let binariesDir = "";
  let requireBinaries = false;
  for (let i = 0; i < argv.length; i++) {
    if (argv[i] === "--binaries-dir" && argv[i + 1]) binariesDir = path.resolve(argv[++i]);
    else if (argv[i] === "--require-binaries") requireBinaries = true;
  }
  return { binariesDir, requireBinaries };
}

const { binariesDir, requireBinaries } = parseArgs(process.argv.slice(2));

const PLATFORMS = [
  { pkg: "darwin-arm64", os: "darwin", cpu: "arm64", goos: "darwin", goarch: "arm64", bin: "wg-skills" },
  { pkg: "darwin-x64", os: "darwin", cpu: "x64", goos: "darwin", goarch: "amd64", bin: "wg-skills" },
  { pkg: "linux-x64", os: "linux", cpu: "x64", goos: "linux", goarch: "amd64", bin: "wg-skills" },
  { pkg: "linux-arm64", os: "linux", cpu: "arm64", goos: "linux", goarch: "arm64", bin: "wg-skills" },
  { pkg: "win32-x64", os: "win32", cpu: "x64", goos: "windows", goarch: "amd64", bin: "wg-skills.exe" },
  { pkg: "win32-arm64", os: "win32", cpu: "arm64", goos: "windows", goarch: "arm64", bin: "wg-skills.exe" },
];

function findGoReleaserBinary(distRoot, p) {
  if (!distRoot || !fs.existsSync(distRoot)) return null;
  const entries = fs.readdirSync(distRoot, { withFileTypes: true });
  // GoReleaser v2 writes builds to dist/<build_id>_<goos>_<goarch>[_v1|_v8.0]/<binary>
  const prefix = `wg-skills_${p.goos}_${p.goarch}`;
  for (const e of entries) {
    if (!e.isDirectory()) continue;
    if (e.name === prefix || e.name.startsWith(prefix + "_")) {
      const candidate = path.join(distRoot, e.name, p.bin);
      if (fs.existsSync(candidate)) return candidate;
    }
  }
  // Fallback: flat <goos>_<goarch>/<bin>
  const flat = path.join(distRoot, `${p.goos}_${p.goarch}`, p.bin);
  if (fs.existsSync(flat)) return flat;
  return null;
}

fs.rmSync(outBase, { recursive: true, force: true });

const optDeps = {};
let copiedCount = 0;
const missing = [];

for (const p of PLATFORMS) {
  const pkgName = `${meta.npmCliPackage}-${p.pkg}`;
  optDeps[pkgName] = meta.version;
  const dir = path.join(outBase, p.pkg);
  const binDir = path.join(dir, "bin");
  fs.mkdirSync(binDir, { recursive: true });

  if (binariesDir) {
    const srcBin = findGoReleaserBinary(binariesDir, p);
    if (srcBin) {
      const dstBin = path.join(binDir, p.bin);
      fs.copyFileSync(srcBin, dstBin);
      if (!p.bin.endsWith(".exe")) fs.chmodSync(dstBin, 0o755);
      copiedCount++;
    } else {
      missing.push(`${pkgName} (${p.goos}/${p.goarch})`);
    }
  } else if (requireBinaries) {
    missing.push(`${pkgName} (no --binaries-dir provided)`);
  }

  fs.copyFileSync(path.join(ROOT, "LICENSE"), path.join(dir, "LICENSE"));

  const pj = {
    name: pkgName,
    version: meta.version,
    description: `${meta.cliBinary} static Go binary for ${p.pkg}`,
    license: meta.license,
    repository: { type: "git", url: `git+${meta.repositoryUrl}.git` },
    os: [p.os],
    cpu: [p.cpu],
    files: [`bin/${p.bin}`, "LICENSE"],
  };
  fs.writeFileSync(path.join(dir, "package.json"), JSON.stringify(pj, null, 2) + "\n");
}

if (requireBinaries && missing.length > 0) {
  console.error(`ERROR: missing required native binaries:\n  - ${missing.join("\n  - ")}`);
  process.exit(1);
}

// Meta package (NO postinstall script!)
const metaDir = path.join(outBase, "cli");
fs.mkdirSync(path.join(metaDir, "bin"), { recursive: true });
fs.cpSync(path.join(ROOT, "skills"), path.join(metaDir, "skills"), { recursive: true });
fs.copyFileSync(path.join(ROOT, "LICENSE"), path.join(metaDir, "LICENSE"));
fs.copyFileSync(path.join(ROOT, "README.md"), path.join(metaDir, "README.md"));

const shim = `#!/usr/bin/env node
import { spawnSync } from "node:child_process";
import { createRequire } from "node:module";
import path from "node:path";

const require = createRequire(import.meta.url);
const key = \`\${process.platform}-\${process.arch}\`;
const binName = process.platform === "win32" ? "wg-skills.exe" : "wg-skills";
const pkg = \`${meta.npmCliPackage}-\${key}\`;

let binPath = null;
try {
  const pkgJson = require.resolve(\`\${pkg}/package.json\`);
  binPath = path.join(path.dirname(pkgJson), "bin", binName);
} catch {}

if (!binPath) {
  console.error(\`wg-skills native binary package (\${pkg}) is not installed for \${key}. Install via:\`);
  console.error("  brew install wundergraph/tap/wg-skills");
  console.error("  https://github.com/${meta.repository}/releases/tag/v${meta.version}");
  process.exit(127);
}

const res = spawnSync(binPath, process.argv.slice(2), { stdio: "inherit" });
process.exit(res.status ?? 1);
`;
fs.writeFileSync(path.join(metaDir, "bin", "wg-skills.mjs"), shim, { mode: 0o755 });

const metaPkg = {
  name: meta.npmCliPackage,
  version: meta.version,
  description: meta.description,
  license: meta.license,
  type: "module",
  repository: { type: "git", url: `git+${meta.repositoryUrl}.git` },
  homepage: meta.homepage,
  bin: { [meta.cliBinary]: "bin/wg-skills.mjs" },
  files: ["bin/wg-skills.mjs", "skills/", "README.md", "LICENSE"],
  engines: { node: ">=20" },
  optionalDependencies: optDeps,
};
fs.writeFileSync(path.join(metaDir, "package.json"), JSON.stringify(metaPkg, null, 2) + "\n");
console.log(
  `Generated npm v12-safe meta-package + ${PLATFORMS.length} platform optionalDependencies packages under packaging/npm/dist/` +
    (binariesDir ? ` (${copiedCount}/${PLATFORMS.length} native binaries copied).` : " (metadata-only dry run).")
);
