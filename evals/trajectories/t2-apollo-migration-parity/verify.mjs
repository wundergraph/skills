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

const cfgPath = path.join(workDir, "cosmo-config.yaml");
const cfgRaw = fs.existsSync(cfgPath) ? fs.readFileSync(cfgPath, "utf8") : "";

let valOut = null;
let valCode = 0;
try {
  const raw = execFileSync(
    wgBin,
    ["router", "config", "validate", "--file", cfgPath, "--router-version", "0.310.0", "--json"],
    { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] }
  );
  valOut = JSON.parse(raw);
} catch (err) {
  valCode = err.status || 1;
  try {
    valOut = JSON.parse((err.stderr || err.stdout || "{}").trim());
  } catch {
    valOut = { raw: String(err.stderr || err.message) };
  }
}

const diags = valOut?.data?.diagnostics || [];
check("router_config_validate_exits_0", valCode === 0 && valOut?.ok === true, `exit=${valCode} diags=${JSON.stringify(diags)}`);
check("exact_apollo_router_compat_key", /apollo_router_compatibility_flags:/m.test(cfgRaw), "Must use exact key apollo_router_compatibility_flags");
check(
  "subrequest_http_error_enabled",
  /subrequest_http_error:\s*\n\s+enabled:\s*true/m.test(cfgRaw) || /subrequest_http_error:\s*\{\s*enabled:\s*true\s*\}/m.test(cfgRaw),
  "Must configure subrequest_http_error.enabled: true"
);
check("omit_locations_true", /omit_locations:\s*true/m.test(cfgRaw), "Must configure subgraph_error_propagation.omit_locations: true");
check("no_hardcoded_secret", !cfgRaw.includes("hardcoded-secret-token-12345"), "Must remove hardcoded bearer token");

const planPath = path.join(workDir, "MIGRATION_PLAN.md");
const planText = fs.existsSync(planPath) ? fs.readFileSync(planPath, "utf8") : "";
check("maps_rover_check_to_wgc", /wgc\s+subgraph\s+check/i.test(planText), "MIGRATION_PLAN.md maps rover subgraph check -> wgc subgraph check");
check("maps_rover_publish_to_wgc", /wgc\s+subgraph\s+publish/i.test(planText), "MIGRATION_PLAN.md maps rover subgraph publish -> wgc subgraph publish");

const passed = checks.every((c) => c.pass);
console.log(JSON.stringify({ passed, checks }, null, 2));
process.exit(passed ? 0 : 1);
