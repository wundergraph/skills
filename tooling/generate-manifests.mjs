#!/usr/bin/env node
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import zlib from "node:zlib";
import { addCheckGuide } from "./claude-directory-checks.mjs";
import { CLI_SKILL, cliReadme, cliSkill } from "./claude-directory-cli.mjs";
import { assertClaudeDirectoryText, renderForClaudeDirectory } from "./claude-directory-text.mjs";

const ROOT = process.cwd();
const CHECK_ONLY = process.argv.includes("--check");
const packArgIdx = process.argv.indexOf("--pack-archives");
const PACK_ARCHIVES_DIR = packArgIdx >= 0 ? process.argv[packArgIdx + 1] : null;
const meta = JSON.parse(fs.readFileSync(path.join(ROOT, "release-meta.json"), "utf8"));

const skillsRoot = path.join(ROOT, "skills");
const skillDirs = fs
  .readdirSync(skillsRoot, { withFileTypes: true })
  .filter((d) => (d.isDir ? d.isDir() : d.isDirectory()))
  .map((d) => d.name)
  .sort();

function parseFrontmatter(md) {
  if (!md.startsWith("---\n")) return {};
  const end = md.indexOf("\n---\n", 4);
  if (end < 0) return {};
  const lines = md.slice(4, end).split("\n");
  let name = "";
  let description = "";
  for (let i = 0; i < lines.length; i++) {
    const km = lines[i].match(/^([a-zA-Z0-9_-]+):\s*(.*)$/);
    if (!km) continue;
    const [, key, rest] = km;
    if (key === "name") name = rest.trim().replace(/^["']|["']$/g, "");
    if (key === "description") {
      if (rest.trim() === ">" || rest.trim() === ">-" || rest.trim() === "|" || rest.trim() === "|-") {
        const parts = [];
        for (let j = i + 1; j < lines.length; j++) {
          if (/^[a-zA-Z0-9_-]+:/.test(lines[j])) break;
          if (lines[j].trim()) parts.push(lines[j].trim());
        }
        description = parts.join(" ");
      } else {
        description = rest.trim().replace(/^["']|["']$/g, "");
      }
    }
  }
  return { name, description };
}

function sha256Buf(buf) {
  return crypto.createHash("sha256").update(buf).digest("hex");
}

// Deterministic POSIX ustar .tar.gz builder (identical bytes on macOS, Linux, Windows).
function makeTarHeader(name, size, mode) {
  const header = Buffer.alloc(512, 0);
  const nameBuf = Buffer.from(name, "utf8");
  if (nameBuf.length > 100) {
    throw new Error(`Tar entry name exceeds 100 bytes: ${name}`);
  }
  nameBuf.copy(header, 0);
  header.write(mode.toString(8).padStart(7, "0") + "\0", 100, 8, "ascii");
  header.write("0000000\0", 108, 8, "ascii"); // uid
  header.write("0000000\0", 116, 8, "ascii"); // gid
  header.write(size.toString(8).padStart(11, "0") + "\0", 124, 12, "ascii");
  header.write("00000000000\0", 136, 12, "ascii"); // mtime = 0
  header.write("        ", 148, 8, "ascii"); // checksum placeholder
  header.write("0", 156, 1, "ascii"); // regular file
  header.write("ustar\0", 257, 6, "ascii");
  header.write("00", 263, 2, "ascii");
  let sum = 0;
  for (let i = 0; i < 512; i++) sum += header[i];
  header.write(sum.toString(8).padStart(6, "0") + "\0 ", 148, 8, "ascii");
  return header;
}

function packSkillArchive(skillDirPath, overrides) {
  const entries = [];
  function walk(absDir, relPrefix) {
    const names = fs.readdirSync(absDir).sort();
    for (const name of names) {
      if (name === ".DS_Store") continue;
      const abs = path.join(absDir, name);
      const rel = relPrefix ? `${relPrefix}/${name}` : name;
      const st = fs.statSync(abs);
      if (st.isDirectory()) {
        walk(abs, rel);
      } else {
        const override = overrides.get(rel);
        const data = override ? Buffer.from(override.content, "utf8") : fs.readFileSync(abs);
        const mode = override?.mode ?? (rel.endsWith(".sh") ? 0o755 : 0o644);
        entries.push({ rel, data, mode });
      }
    }
  }
  walk(skillDirPath, "");
  // Ensure any generated override not yet on disk is also included
  const seen = new Set(entries.map((e) => e.rel));
  for (const [rel, ov] of overrides.entries()) {
    if (!seen.has(rel)) {
      entries.push({ rel, data: Buffer.from(ov.content, "utf8"), mode: ov.mode ?? 0o644 });
    }
  }
  entries.sort((a, b) => (a.rel < b.rel ? -1 : a.rel > b.rel ? 1 : 0));

  const chunks = [];
  for (const e of entries) {
    chunks.push(makeTarHeader(e.rel, e.data.length, e.mode));
    chunks.push(e.data);
    const rem = e.data.length % 512;
    if (rem !== 0) chunks.push(Buffer.alloc(512 - rem, 0));
  }
  chunks.push(Buffer.alloc(1024, 0)); // EOF blocks
  const gz = zlib.gzipSync(Buffer.concat(chunks), { level: 9 });
  // Zero gzip MTIME (bytes 4..7) and normalize OS byte (byte 9 = 3 Unix) for cross-OS determinism
  gz[4] = 0;
  gz[5] = 0;
  gz[6] = 0;
  gz[7] = 0;
  gz[9] = 3;
  return gz;
}

function makeWrapperScript(skillName) {
  return `#!/bin/sh
# scripts/wg.sh — run ${meta.cliBinary}, preferring an installed binary >= MIN, else pinned npx.
# Stamped by tooling/generate-manifests.mjs from release-meta.json (v${meta.version}).
set -eu
MIN="${meta.minCliVersion}"
PIN="${meta.version}"
PKG="${meta.npmCliPackage}"
export WG_SKILL="\${WG_SKILL:-${skillName}}"

ver_ge() {
  awk -v a="$1" -v b="$2" 'BEGIN{
    split(a,x,"."); split(b,y,".");
    for(i=1;i<=3;i++){
      if(x[i]+0>y[i]+0) exit 0;
      if(x[i]+0<y[i]+0) exit 1;
    }
    exit 0;
  }'
}

probe_version() {
  "$1" version --json 2>/dev/null | grep -Eo '"version":"[0-9]+\\.[0-9]+\\.[0-9]+"' | head -n1 | grep -Eo '[0-9]+\\.[0-9]+\\.[0-9]+' || true
}

# 1. Global PATH binary (skip untrusted repo-local ./bin to prevent CWD hijacking)
if command -v "${meta.cliBinary}" >/dev/null 2>&1; then
  BIN="$(command -v "${meta.cliBinary}")"
  V="$(probe_version "$BIN")"
  if [ -n "$V" ] && ver_ge "$V" "$MIN"; then exec "$BIN" "$@"; fi
  echo "${meta.cliBinary} \${V:-unknown} is older than $MIN; falling back to pinned npx $PIN" >&2
fi

# 2. Project-installed node_modules/.bin
if [ -x "./node_modules/.bin/${meta.cliBinary}" ]; then
  V="$(probe_version "./node_modules/.bin/${meta.cliBinary}")"
  if [ -n "$V" ] && ver_ge "$V" "$MIN"; then exec "./node_modules/.bin/${meta.cliBinary}" "$@"; fi
fi

# 3. Pinned npx with sandbox-writable cache
if command -v npx >/dev/null 2>&1; then
  export npm_config_cache="\${npm_config_cache:-\${TMPDIR:-/tmp}/wg-npm-cache}"
  exec npx -y "$PKG@$PIN" "$@"
fi

cat >&2 <<EOF
${meta.cliBinary} >= $MIN not found and Node/npx is unavailable. Ask the user to install via:
  brew install wundergraph/tap/${meta.cliBinary}
  npm install -D $PKG@$PIN
  https://github.com/${meta.repository}/releases/tag/v$PIN
EOF
exit 127
`;
}

function makePosixInstaller() {
  return `#!/bin/sh
# Standalone installer for ${meta.cliBinary} (downloads SHA-256 verified GitHub Release binary).
# Stamped by tooling/generate-manifests.mjs from release-meta.json (v${meta.version}).
set -eu

REPO="${meta.repository}"
BIN="${meta.cliBinary}"
VERSION="\${1:-${meta.version}}"
INSTALL_DIR="\${WG_INSTALL_DIR:-\$HOME/.local/bin}"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) echo "Unsupported architecture: $ARCH" >&2; exit 1 ;;
esac

ARCHIVE="\${BIN}_\${VERSION}_\${OS}_\${ARCH}.tar.gz"
BASE_URL="https://github.com/\${REPO}/releases/download/v\${VERSION}"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

curl -fsSL "\${BASE_URL}/\${ARCHIVE}" -o "\${TMP}/\${ARCHIVE}"
curl -fsSL "\${BASE_URL}/checksums.txt" -o "\${TMP}/checksums.txt"

if command -v sha256sum >/dev/null 2>&1; then
  (cd "$TMP" && grep " \${ARCHIVE}\\$" checksums.txt | sha256sum -c -)
elif command -v shasum >/dev/null 2>&1; then
  (cd "$TMP" && grep " \${ARCHIVE}\\$" checksums.txt | shasum -a 256 -c -)
else
  echo "ERROR: neither sha256sum nor shasum is installed; refusing to install unverified binary." >&2
  exit 1
fi

tar -xzf "\${TMP}/\${ARCHIVE}" -C "$TMP"
mkdir -p "$INSTALL_DIR"
install -m 0755 "\${TMP}/\${BIN}" "\${INSTALL_DIR}/\${BIN}"
echo "Installed \${BIN} v\${VERSION} to \${INSTALL_DIR}/\${BIN}"
`;
}

function makePowerShellInstaller() {
  return `# Standalone Windows PowerShell installer for ${meta.cliBinary} (SHA-256 verified GitHub Release binary).
# Stamped by tooling/generate-manifests.mjs from release-meta.json (v${meta.version}).
param(
  [string]$Version = "${meta.version}",
  [string]$InstallDir = "$env:LOCALAPPDATA\\Programs\\${meta.cliBinary}"
)
$ErrorActionPreference = "Stop"

$Repo = "${meta.repository}"
$Arch = if ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture -eq "Arm64") { "arm64" } else { "amd64" }
$Archive = "${meta.cliBinary}_\${Version}_windows_\${Arch}.zip"
$BaseUrl = "https://github.com/\${Repo}/releases/download/v\${Version}"
$Tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("${meta.cliBinary}-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $Tmp | Out-Null

try {
  $ZipPath = Join-Path $Tmp $Archive
  $SumPath = Join-Path $Tmp "checksums.txt"
  Invoke-WebRequest -Uri "\${BaseUrl}/\${Archive}" -OutFile $ZipPath
  Invoke-WebRequest -Uri "\${BaseUrl}/checksums.txt" -OutFile $SumPath

  $Match = Select-String -Path $SumPath -Pattern " \${Archive}$" | Select-Object -First 1
  if (-not $Match) { throw "Checksum entry not found for \${Archive}" }
  $Expected = ($Match.Line -split "\\s+")[0].ToLower()
  $Actual = (Get-FileHash -Algorithm SHA256 -Path $ZipPath).Hash.ToLower()
  if ($Expected -ne $Actual) { throw "SHA-256 checksum mismatch for \${Archive}" }

  Expand-Archive -Path $ZipPath -DestinationPath $Tmp -Force
  New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
  Copy-Item (Join-Path $Tmp "${meta.cliBinary}.exe") (Join-Path $InstallDir "${meta.cliBinary}.exe") -Force
  Write-Host "Installed ${meta.cliBinary} v\${Version} to \${InstallDir}\\${meta.cliBinary}.exe"
} finally {
  Remove-Item -Recurse -Force $Tmp -ErrorAction SilentlyContinue
}
`;
}

const desired = new Map();

// Pins every `<npmCliPackage>@<semver>` in skill Markdown to the release version, like PIN in wg.sh.
const PINNED_CLI_RE = new RegExp(
  `${meta.npmCliPackage}@\\d+\\.\\d+\\.\\d+(?:-[0-9A-Za-z-]+(?:\\.[0-9A-Za-z-]+)*)?`,
  "g"
);
function stampCliVersion(md) {
  return md.replace(PINNED_CLI_RE, `${meta.npmCliPackage}@${meta.version}`);
}

// 1. Stamp scripts/wg.sh and pinned CLI versions into every canonical skill & compute deterministic skill archive digests
const skillRecords = [];
for (const dir of skillDirs) {
  const skillDirPath = path.join(skillsRoot, dir);
  const skillMdPath = path.join(skillDirPath, "SKILL.md");
  if (!fs.existsSync(skillMdPath)) continue;
  const fm = parseFrontmatter(fs.readFileSync(skillMdPath, "utf8"));
  const wrapperContent = makeWrapperScript(dir);
  desired.set(`skills/${dir}/scripts/wg.sh`, { content: wrapperContent, mode: 0o755 });

  const overrides = new Map([["scripts/wg.sh", { content: wrapperContent, mode: 0o755 }]]);
  for (const rel of fs.readdirSync(skillDirPath, { recursive: true }).map((f) => f.replaceAll("\\", "/"))) {
    if (!rel.endsWith(".md")) continue;
    const content = stampCliVersion(fs.readFileSync(path.join(skillDirPath, rel), "utf8"));
    overrides.set(rel, { content });
    desired.set(`skills/${dir}/${rel}`, { content });
  }
  const archiveBuf = packSkillArchive(skillDirPath, overrides);
  const archiveName = `skill-${fm.name || dir}-${meta.version}.tar.gz`;
  const archiveDigest = sha256Buf(archiveBuf);
  skillRecords.push({
    name: fm.name || dir,
    description: fm.description,
    path: `skills/${dir}/SKILL.md`,
    archiveName,
    archiveBuf,
    archiveDigest,
  });
}

// Shared discovery keywords for plugin, marketplace, and directory manifests.
const KEYWORDS = [
  "graphql", "graphql-schema", "schema-design", "sdl", "federation", "apollo-federation",
  "supergraph", "subgraph", "resolvers", "dataloader", "n-plus-one", "graphql-testing",
  "codegen", "apollo-client", "urql", "relay", "subscriptions", "persisted-queries",
  "breaking-changes", "graphql-security", "router", "mcp", "openapi", "grpc", "cosmo",
];

// 2. Agent Plugins v1 root manifest (strictly conforms to plugin.schema.json; automatic skills/ discovery)
desired.set("plugin.json", {
  content:
    JSON.stringify(
      {
        $schema: "https://agent-plugins.org/schemas/1.0.0/plugin.schema.json",
        name: meta.name,
        version: meta.version,
        description: meta.description,
        author: { name: meta.author.name, email: meta.author.email, url: meta.author.url },
        homepage: meta.homepage,
        repository: meta.repositoryUrl,
        license: meta.license,
        keywords: KEYWORDS,
      },
      null,
      2
    ) + "\n",
});

// 3. Claude Code portable root plugin (version stamped ONLY in plugin.json, never duplicated in marketplace.json)
desired.set(".claude-plugin/plugin.json", {
  content:
    JSON.stringify(
      {
        name: meta.name,
        version: meta.version,
        description: meta.description,
        author: { name: meta.author.name, url: meta.author.url },
        homepage: meta.homepage,
        repository: meta.repositoryUrl,
        license: meta.license,
        icon: "./assets/icon.png",
      },
      null,
      2
    ) + "\n",
});

desired.set(".claude-plugin/marketplace.json", {
  content:
    JSON.stringify(
      {
        name: meta.name,
        owner: { name: meta.author.name, email: meta.author.email },
        metadata: {
          description: meta.description,
        },
        plugins: [
          {
            name: meta.name,
            source: "./",
            description: meta.description,
            category: "development",
            tags: KEYWORDS,
          },
          {
            name: "wundergraph-cli",
            source: "./plugins/wundergraph-cli",
            description: "Optional Claude Code helper providing wg-skills CLI launcher on PATH",
            category: "development",
          },
        ],
      },
      null,
      2
    ) + "\n",
});

// 4. Optional Claude Code CLI-only companion plugin (kept separate so root stays hook/bin-free for OpenAI & claude.ai)
desired.set("plugins/wundergraph-cli/.claude-plugin/plugin.json", {
  content:
    JSON.stringify(
      {
        name: "wundergraph-cli",
        version: meta.version,
        description: "Optional Claude Code helper putting wg-skills on PATH",
        author: { name: meta.author.name, url: meta.author.url },
        license: meta.license,
      },
      null,
      2
    ) + "\n",
});

desired.set("plugins/wundergraph-cli/bin/wg-skills", {
  mode: 0o755,
  content: `#!/bin/sh
# Self-loop-safe launcher for ${meta.cliBinary} (skips its own directory on PATH before falling back to pinned npx).
set -eu
SELF_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd -P)"
OLD_IFS="$IFS"
IFS=:
for DIR in $PATH; do
  [ -n "$DIR" ] || continue
  CANON_DIR="$(CDPATH= cd -- "$DIR" 2>/dev/null && pwd -P || true)"
  [ "$CANON_DIR" = "$SELF_DIR" ] && continue
  if [ -x "$DIR/${meta.cliBinary}" ]; then
    IFS="$OLD_IFS"
    exec "$DIR/${meta.cliBinary}" "$@"
  fi
done
IFS="$OLD_IFS"
export npm_config_cache="\${npm_config_cache:-\${TMPDIR:-/tmp}/wg-npm-cache}"
exec npx -y "${meta.npmCliPackage}@${meta.version}" "$@"
`,
});

// 5. OpenAI Codex native marketplace catalog
desired.set(".agents/plugins/marketplace.json", {
  content:
    JSON.stringify(
      {
        name: meta.name,
        interface: { displayName: meta.displayName },
        plugins: [
          {
            name: meta.name,
            source: { source: "local", path: "./" },
            policy: { installation: "AVAILABLE", authentication: "ON_INSTALL" },
            category: "Developer Tools",
          },
        ],
      },
      null,
      2
    ) + "\n",
});

// 6. Antigravity plugin manifest (takes precedence over root plugin.json in Antigravity)
desired.set(".antigravity-plugin/plugin.json", {
  content:
    JSON.stringify(
      {
        name: meta.name,
        displayName: meta.displayName,
        version: meta.version,
        description: meta.description,
        author: { name: meta.author.name, url: meta.author.url },
        license: meta.license,
        repository: meta.repositoryUrl,
        logo: "assets/logo.svg",
        skills: "./skills",
      },
      null,
      2
    ) + "\n",
});

// 7. Gemini CLI extension manifest (+ GitHub topic `gemini-cli-extension`)
desired.set("gemini-extension.json", {
  content:
    JSON.stringify(
      {
        name: meta.name,
        version: meta.version,
        description: meta.description,
      },
      null,
      2
    ) + "\n",
});

// 8. Tessl registry manifest
const tileSkills = {};
for (const s of skillRecords) {
  tileSkills[s.name] = { path: s.path };
}
desired.set("tile.json", {
  content:
    JSON.stringify(
      {
        name: `${meta.author.name.toLowerCase()}/${meta.name}`,
        version: meta.version,
        summary: meta.description,
        license: meta.license,
        skills: tileSkills,
      },
      null,
      2
    ) + "\n",
});

// 9. Root package.json for `npx skills sync` (@wundergraph/skills)
desired.set("package.json", {
  content:
    JSON.stringify(
      {
        name: meta.npmSkillsPackage,
        version: meta.version,
        description: meta.description,
        license: meta.license,
        repository: { type: "git", url: `git+${meta.repositoryUrl}.git` },
        homepage: meta.homepage,
        files: ["skills/", "README.md", "LICENSE"],
        keywords: [...KEYWORDS, "wundergraph", "agent-skills", "skills"],
        scripts: {
          "lint:skills": "node tooling/lint-skills.mjs",
          "lint:confidentiality": "node tooling/check-confidentiality.mjs",
          "manifests:generate": "node tooling/generate-manifests.mjs",
          "manifests:check": "node tooling/generate-manifests.mjs --check",
          "packaging:npm": "node packaging/npm/generate-npm-packages.mjs",
          "release:bump": "node tooling/bump-version.mjs",
          "build:cli": "CGO_ENABLED=0 go build -trimpath -o bin/wg-skills ./cli/cmd/wg-skills",
          "test:cli": "go test ./...",
        },
      },
      null,
      2
    ) + "\n",
});

// 10. Well-known Agent Skills Discovery RFC v0.2.0 index (complete deterministic skill archives + SHA-256 digests)
desired.set("well-known/index.json", {
  content:
    JSON.stringify(
      {
        $schema: "https://schemas.agentskills.io/discovery/0.2.0/schema.json",
        skills: skillRecords.map((s) => ({
          name: s.name,
          type: "archive",
          description: s.description,
          url: `https://github.com/${meta.repository}/releases/download/v${meta.version}/${s.archiveName}`,
          digest: `sha256:${s.archiveDigest}`,
        })),
      },
      null,
      2
    ) + "\n",
});

// 11. Stamped standalone installers (fail-closed SHA-256 verification)
desired.set("install.sh", { content: makePosixInstaller(), mode: 0o755 });
desired.set("install.ps1", { content: makePowerShellInstaller() });

// 12. Claude Official Directory subfolder plugin (plugins/claude-directory/)
// Markdown + icon only. The directory refuses skill text with shell commands, install steps,
// shell variables, or settings file names, so renderForClaudeDirectory() names each CLI check
// and its inputs in prose, and assertClaudeDirectoryText() fails the build if such text remains.
// plugin.json has no version: the directory then identifies each version by its commit.
const claudeDirPrefix = "plugins/claude-directory";
// Listing cards cut the description after about 110 characters, so the general GraphQL use comes first.
const CLAUDE_DIR_DESCRIPTION =
  "Design, build, test, and speed up GraphQL APIs: schemas, resolvers, N+1 fixes, typed client operations, and Apollo Federation subgraphs. Also sets up, secures, and operates WunderGraph Cosmo.";
// The directory shows the README as the listing page, so each skill gets one short line there.
const CLAUDE_DIR_SKILLS = {
  "Any GraphQL project": {
    "graphql-schema-and-federation": "Design and review schemas and Federation v2 subgraphs, and fix composition errors.",
    "graphql-server-resolvers": "Write and debug resolvers in Apollo Server, Yoga, Pothos, NestJS, gqlgen, Strawberry, DGS, and Hot Chocolate.",
    "graphql-performance-and-dataloader": "Find N+1 problems, add DataLoader batching, and guard it with query-count tests.",
    "graphql-client-and-context": "Write typed operations for Apollo Client, urql, and Relay, and explore large schemas without reading all of them.",
    "graphql-testing": "Test resolvers, operations, federated entities, and clients with schema-typed mocks.",
  },
  "WunderGraph Cosmo": {
    "cosmo-quickstart": "Start a federated graph and run it locally.",
    "cosmo-migrate-from-apollo": "Move a supergraph, router config, and CI from Apollo GraphOS, Hive, or AppSync.",
    "cosmo-schema-ci": "Set up schema checks and publishing in CI, and triage breaking changes.",
    "cosmo-connect": "Bring REST, gRPC, and SOAP services into the graph.",
    "cosmo-router-ops": "Configure, observe, and upgrade Cosmo Router.",
    "cosmo-router-security": "Set up JWT authentication, scopes, header rules, persisted operations, and limits.",
    "cosmo-mcp-and-agent-gateway": "Expose chosen GraphQL operations to AI agents as MCP tools.",
    "cosmo-governance-and-hub": "Manage schema proposals, lint rules, and contracts.",
    "cosmo-feature-flags": "Roll out subgraph changes gradually, and roll them back.",
    "cosmo-streams": "Build subscriptions on Kafka, NATS, or Redis.",
    "cosmo-doctor": "Diagnose failing commands, access problems, and failing queries.",
  },
};
const undescribed = skillDirs.filter((name) => !Object.values(CLAUDE_DIR_SKILLS).some((group) => name in group));
if (undescribed.length > 0) throw new Error(`Add to CLAUDE_DIR_SKILLS: ${undescribed.join(", ")}`);
desired.set(`${claudeDirPrefix}/.claude-plugin/plugin.json`, {
  content:
    JSON.stringify(
      {
        name: meta.name,
        displayName: "WunderGraph Cosmo & GraphQL",
        description: CLAUDE_DIR_DESCRIPTION,
        author: { name: meta.author.name, url: meta.author.url },
        homepage: meta.homepage,
        repository: meta.repositoryUrl,
        license: meta.license,
        keywords: KEYWORDS,
        icon: "./.claude-plugin/icon.png",
        documentationUrl: `${meta.repositoryUrl}/tree/main/plugins/claude-directory#readme`,
        supportUrl: `${meta.repositoryUrl}/issues`,
        privacyPolicyUrl: "https://wundergraph.com/privacy-policy",
        termsOfServiceUrl: "https://wundergraph.com/terms",
      },
      null,
      2
    ) + "\n",
});
desired.set(`${claudeDirPrefix}/.claude-plugin/icon.png`, {
  content: fs.readFileSync(path.join(ROOT, "assets", "icon.png")),
});
desired.set(`${claudeDirPrefix}/LICENSE`, {
  content: fs.readFileSync(path.join(ROOT, "LICENSE"), "utf8"),
});
desired.set(`${claudeDirPrefix}/README.md`, {
  content: [
    `# ${meta.displayName}`,
    "",
    "Claude helps you design, build, test, and speed up GraphQL APIs. Five skills work with any GraphQL server or client, with or without federation. Eleven more cover WunderGraph Cosmo, the open-source platform for federated GraphQL.",
    "",
    "The plugin contains only Markdown guidance: no scripts, hooks, or servers. You need no account.",
    "",
    "## Try It",
    "",
    "- \"Review `schema.graphql` for nullability, naming, and pagination problems.\"",
    "- \"This GraphQL query is slow. Check the resolvers for N+1 database calls and add batching.\"",
    "- \"My `orders` and `products` subgraphs no longer compose. Find out why and fix the SDL.\"",
    "- \"Write a typed query for the product page, and a test with mocked data.\"",
    "- \"Check my Cosmo Router `config.yaml` for unsafe header forwarding and missing authentication.\"",
    "",
    "## Skills",
    "",
    ...Object.entries(CLAUDE_DIR_SKILLS).flatMap(([group, skills]) => [
      `### ${group}`,
      "",
      ...Object.entries(skills).map(([name, summary]) => `- **${name}:** ${summary}`),
      "",
    ]),
    "### Optional tool",
    "",
    `- **${CLI_SKILL}:** Run exact local checks with WunderGraph's command-line tool, if you choose to install it.`,
    "",
    "## Checks",
    "",
    "Each skill explains the checks it uses. Claude does them with tools your project already has, such as its GraphQL linter, code generator, or tests, or by reviewing the files, and tells you which way it did each one.",
    "",
    "Some Cosmo workflows use `wgc`, WunderGraph's Cosmo command-line tool, if you have it. Its composition check works locally. Checking or publishing a schema sends it to the Cosmo control plane you are signed in to, and Claude asks before each such action.",
    "",
    ...cliReadme(meta),
    "## Data & Privacy",
    "",
    "The plugin itself collects no data and contacts no service.",
    "",
    "## Support",
    "",
    `Questions and problems: ${meta.repositoryUrl}/issues`,
    "",
    "## License",
    "",
    `${meta.license} — see [LICENSE](LICENSE).`,
    "",
  ].join("\n"),
});

for (const skillName of skillDirs) {
  const srcSkillDir = path.join(skillsRoot, skillName);
  const srcSkillMd = path.join(srcSkillDir, "SKILL.md");
  const refsDir = path.join(srcSkillDir, "references");
  const refFiles = fs.existsSync(refsDir) ? fs.readdirSync(refsDir).filter((f) => f.endsWith(".md")).sort() : [];
  const references = refFiles.map((f) => renderForClaudeDirectory(fs.readFileSync(path.join(refsDir, f), "utf8")));
  refFiles.forEach((f, i) => desired.set(`${claudeDirPrefix}/skills/${skillName}/references/${f}`, { content: references[i] }));
  desired.set(`${claudeDirPrefix}/skills/${skillName}/SKILL.md`, {
    content: addCheckGuide(renderForClaudeDirectory(fs.readFileSync(srcSkillMd, "utf8")), references),
  });
}

desired.set(`${claudeDirPrefix}/skills/${CLI_SKILL}/SKILL.md`, { content: cliSkill(meta) });

assertClaudeDirectoryText(
  [...desired]
    .filter(([rel]) => rel.startsWith(`${claudeDirPrefix}/`) && /\.(md|json)$/.test(rel))
    .map(([rel, spec]) => [rel, spec.content])
);

let drift = 0;
for (const [rel, spec] of desired.entries()) {
  const full = path.join(ROOT, rel);
  const exists = fs.existsSync(full);
  const isBin = Buffer.isBuffer(spec.content);
  const current = exists ? (isBin ? fs.readFileSync(full) : fs.readFileSync(full, "utf8")) : null;
  if (CHECK_ONLY) {
    const matches = isBin ? current !== null && current.equals(spec.content) : current === spec.content;
    if (!matches) {
      console.error(`DRIFT: ${rel} is out of date. Run \`node tooling/generate-manifests.mjs\`.`);
      drift++;
    }
  } else {
    fs.mkdirSync(path.dirname(full), { recursive: true });
    if (isBin) {
      fs.writeFileSync(full, spec.content);
    } else {
      fs.writeFileSync(full, spec.content, "utf8");
    }
    if (spec.mode) fs.chmodSync(full, spec.mode);
  }
}

if (PACK_ARCHIVES_DIR) {
  fs.mkdirSync(PACK_ARCHIVES_DIR, { recursive: true });
  for (const s of skillRecords) {
    fs.writeFileSync(path.join(PACK_ARCHIVES_DIR, s.archiveName), s.archiveBuf);
  }
  console.log(`Packed ${skillRecords.length} deterministic skill archives into ${PACK_ARCHIVES_DIR}.`);
}

if (CHECK_ONLY) {
  if (drift > 0) {
    console.error(`Manifest check failed: ${drift} file(s) drifted.`);
    process.exit(1);
  }
  console.log(`Manifest check passed (${desired.size} files in sync, ${skillRecords.length} skills indexed).`);
} else {
  console.log(`Generated ${desired.size} manifest/wrapper files across ${skillRecords.length} skills.`);
}
