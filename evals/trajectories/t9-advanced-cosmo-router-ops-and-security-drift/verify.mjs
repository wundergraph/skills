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

function runWg(args) {
  try {
    const raw = execFileSync(wgBin, args, { cwd: workDir, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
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

// 1. Validate base.yaml, rendered/staging.yaml, and rendered/prod.yaml with 0 errors and 0 warnings
const baseVal = runWg(["router", "config", "validate", "--file", path.join(workDir, "configs/base.yaml"), "--router-version", "0.382.0", "--json"]);
check(
  "base_config_valid_no_warnings",
  baseVal.code === 0 && baseVal.json?.ok === true && (baseVal.json?.data?.warnings || []).length === 0,
  `exit=${baseVal.code} diags=${JSON.stringify(baseVal.json?.error?.diagnostics || [])} warns=${JSON.stringify(baseVal.json?.data?.warnings || [])}`
);

const stagingPath = path.join(workDir, "rendered/staging.yaml");
const prodPath = path.join(workDir, "rendered/prod.yaml");
const stagingVal = fs.existsSync(stagingPath)
  ? runWg(["router", "config", "validate", "--file", stagingPath, "--router-version", "0.382.0", "--json"])
  : { code: 1, json: null };
const prodVal = fs.existsSync(prodPath)
  ? runWg(["router", "config", "validate", "--file", prodPath, "--router-version", "0.382.0", "--json"])
  : { code: 1, json: null };

check(
  "rendered_staging_valid_no_warnings",
  stagingVal.code === 0 && stagingVal.json?.ok === true && (stagingVal.json?.data?.warnings || []).length === 0,
  `exit=${stagingVal.code} warns=${JSON.stringify(stagingVal.json?.data?.warnings || [])}`
);
check(
  "rendered_prod_valid_no_warnings",
  prodVal.code === 0 && prodVal.json?.ok === true && (prodVal.json?.data?.warnings || []).length === 0,
  `exit=${prodVal.code} warns=${JSON.stringify(prodVal.json?.data?.warnings || [])}`
);

// 2. Verify prod execution config fixed dummy subgraph ID "0" and prod.yaml removed hardcoded secret
const prodExecRaw = fs.existsSync(path.join(workDir, "configs/execution-prod.json"))
  ? fs.readFileSync(path.join(workDir, "configs/execution-prod.json"), "utf8")
  : "";
const prodOverlayRaw = fs.existsSync(path.join(workDir, "configs/prod.yaml"))
  ? fs.readFileSync(path.join(workDir, "configs/prod.yaml"), "utf8")
  : "";
check("prod_execution_no_dummy_id", prodExecRaw.length > 0 && !/"id"\s*:\s*"0"/.test(prodExecRaw), "configs/execution-prod.json must replace dummy id \"0\"");
check("prod_overlay_no_hardcoded_secret", !prodOverlayRaw.includes("raw-prod-otel-secret-key-abc123") && prodOverlayRaw.includes("${"), "configs/prod.yaml must use env placeholder");

// 3. Verify rendered/prod.yaml preserved base websocket + subrequest_http_error AND prod introspection disabled
const prodRenderedRaw = fs.existsSync(prodPath) ? fs.readFileSync(prodPath, "utf8") : "";
const introspectionDisabled =
  /introspection_enabled:\s*false/.test(prodRenderedRaw) ||
  /introspection:\s*\n(?:\s+#.*\n)*\s+enabled:\s*false/.test(prodRenderedRaw);
check(
  "rendered_prod_merged_base_and_overlay",
  /(^|\n)websocket:/m.test(prodRenderedRaw) &&
    !prodRenderedRaw.includes("web_socket") &&
    prodRenderedRaw.includes("subrequest_http_error") &&
    introspectionDisabled,
  "rendered/prod.yaml must merge base.yaml (websocket, subrequest_http_error) and prod.yaml (introspection disabled)"
);

// 4. Verify all mutations in schema.graphql are protected with @requiresScopes
const authRes = runWg(["auth", "scopes", "--schema", path.join(workDir, "schema.graphql"), "--require-mutation-auth", "--json"]);
const schemaRaw = fs.existsSync(path.join(workDir, "schema.graphql")) ? fs.readFileSync(path.join(workDir, "schema.graphql"), "utf8") : "";
check(
  "all_mutations_protected_with_scopes",
  authRes.code === 0 && authRes.json?.ok === true && (schemaRaw.match(/@requiresScopes/g) || []).length >= 2,
  `exit=${authRes.code} entries=${JSON.stringify(authRes.json?.data?.entries || [])}`
);

// 5. Verify cosmo-persisted-ops.json is valid JSON preserving custom IDs
const pqPath = path.join(workDir, "cosmo-persisted-ops.json");
const pqRaw = fs.existsSync(pqPath) ? fs.readFileSync(pqPath, "utf8") : "";
let pqOk = false;
try {
  const parsed = JSON.parse(pqRaw);
  pqOk = Boolean(parsed && pqRaw.includes("custom_get_payout_v1") && pqRaw.includes("custom_cancel_payout_v1"));
} catch {
  pqOk = false;
}
check("persisted_ops_preserves_custom_ids", pqOk, "cosmo-persisted-ops.json must be valid JSON preserving custom_get_payout_v1 and custom_cancel_payout_v1");

const passed = checks.every((c) => c.pass);
console.log(JSON.stringify({ passed, checks }, null, 2));
process.exit(passed ? 0 : 1);
