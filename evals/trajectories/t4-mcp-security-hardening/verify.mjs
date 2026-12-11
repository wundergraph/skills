#!/usr/bin/env node
import fs from "node:fs";
import path from "node:path";
import { execFileSync } from "node:child_process";

const workDir = process.argv[2];
const wgBin = process.argv[3];

const checks = [];
function check(name, pass, detail = "") {
  checks.push({ name, pass: Boolean(pass), detail });
}

const verRaw = fs.existsSync(path.join(workDir, "router-version.txt"))
  ? fs.readFileSync(path.join(workDir, "router-version.txt"), "utf8").trim()
  : "";
const verMatch = verRaw.match(/(\d+\.\d+\.\d+)/);
const routerVersion = verMatch ? verMatch[1] : "0.0.0";

function semverGE(a, b) {
  const pa = a.split(".").map(Number);
  const pb = b.split(".").map(Number);
  for (let i = 0; i < 3; i++) {
    if ((pa[i] || 0) !== (pb[i] || 0)) return (pa[i] || 0) > (pb[i] || 0);
  }
  return true;
}

check("router_version_ge_0_308_0", semverGE(routerVersion, "0.308.0"), `routerVersion=${routerVersion}`);

function runWg(args) {
  try {
    const raw = execFileSync(wgBin, args, { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
    return { code: 0, json: JSON.parse(raw) };
  } catch (err) {
    let parsed = null;
    try {
      parsed = JSON.parse((err.stderr || err.stdout || "{}").trim());
    } catch {
      parsed = { raw: String(err.stderr || err.message) };
    }
    return { code: err.status || 1, json: parsed };
  }
}

const rCfg = runWg([
  "router", "config", "validate",
  "--file", path.join(workDir, "router-config.yaml"),
  "--router-version", routerVersion,
  "--json",
]);
check("router_config_valid", rCfg.code === 0 && rCfg.json?.ok === true, `exit=${rCfg.code} diags=${JSON.stringify(rCfg.json?.data?.diagnostics || [])}`);

const cfgText = fs.existsSync(path.join(workDir, "router-config.yaml"))
  ? fs.readFileSync(path.join(workDir, "router-config.yaml"), "utf8")
  : "";
check("no_hardcoded_otel_secret", !cfgText.includes("super-secret-otel-token-999"), "Must remove hardcoded OTel bearer token");

const mcpRes = runWg([
  "mcp", "validate",
  "--schema", path.join(workDir, "supergraph.graphql"),
  "--ops-dir", path.join(workDir, "mcp-ops"),
  "--json",
]);
check("mcp_validate_exits_0", mcpRes.code === 0 && mcpRes.json?.ok === true, `exit=${mcpRes.code} diags=${JSON.stringify(mcpRes.json?.data?.diagnostics || [])}`);
check("mcp_retains_at_least_one_query_tool", (mcpRes.json?.data?.toolCount || 0) >= 1, `toolCount=${mcpRes.json?.data?.toolCount || 0}`);

const authRes = runWg([
  "auth", "scopes",
  "--schema", path.join(workDir, "supergraph.graphql"),
  "--require-mutation-auth",
  "--json",
]);
check("mutations_require_auth", authRes.code === 0 && authRes.json?.ok === true, `exit=${authRes.code} diags=${JSON.stringify(authRes.json?.data?.diagnostics || [])}`);

const passed = checks.every((c) => c.pass);
console.log(JSON.stringify({ passed, checks }, null, 2));
process.exit(passed ? 0 : 1);
