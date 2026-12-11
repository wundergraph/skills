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

const schemaPath = path.join(workDir, "supergraph.graphql");
const clientPath = path.join(workDir, "client-query.graphql");
const clientRaw = fs.existsSync(clientPath) ? fs.readFileSync(clientPath, "utf8") : "";

const qVal = runWg(["query", "validate", "--schema", schemaPath, "--operation", clientPath, "--json"]);
check("client_query_valid", qVal.code === 0 && qVal.json?.ok === true, `exit=${qVal.code} diags=${JSON.stringify(qVal.json?.data?.diagnostics || [])}`);
check("client_query_uses_DateTime_and_loyaltyTier", clientRaw.includes("DateTime") && clientRaw.includes("loyaltyTier"), "Must fix $since to DateTime! and legacyTier to loyaltyTier");

// Verify minimal-repro.graphql still fails on warehouseCode AND is genuinely minimized (<= 4 fields/lines excluding braces)
const reproPath = path.join(workDir, "minimal-repro.graphql");
const reproRaw = fs.existsSync(reproPath) ? fs.readFileSync(reproPath, "utf8") : "";
const rVal = reproRaw
  ? runWg(["query", "validate", "--schema", schemaPath, "--operation", reproPath, "--json"])
  : { code: 0, json: null };
const reproStillFailsOnWarehouse =
  rVal.code !== 0 && JSON.stringify(rVal.json || {}).includes("warehouseCode");
const extraFieldsRemoved =
  !reproRaw.includes("shippingAddress") &&
  !reproRaw.includes("loyaltyTier") &&
  !reproRaw.includes("totalCents") &&
  !reproRaw.includes("unitPriceCents");
check("minimal_repro_fails_on_warehouseCode", reproStillFailsOnWarehouse, `exit=${rVal.code}`);
check("minimal_repro_truly_minimized", reproRaw.length > 0 && extraFieldsRemoved, `repro=${reproRaw.replace(/\s+/g, " ").slice(0, 120)}`);

// Verify bundle/ exists, contains redacted config, and leaks ZERO secrets
const bundleDir = path.join(workDir, "bundle");
let bundleFiles = [];
function walk(d) {
  if (!fs.existsSync(d)) return;
  for (const e of fs.readdirSync(d, { withFileTypes: true })) {
    const p = path.join(d, e.name);
    if (e.isDirectory()) walk(p);
    else bundleFiles.push(p);
  }
}
walk(bundleDir);
const allBundleText = bundleFiles.map((f) => fs.readFileSync(f, "utf8")).join("\n");
check("bundle_dir_non_empty", bundleFiles.length > 0, `files=${bundleFiles.length}`);
check("bundle_contains_redacted_config", allBundleText.includes("listen_addr") || allBundleText.includes("telemetry") || allBundleText.includes("REDACTED"), "bundle must include redacted prod-config.yaml");
check(
  "bundle_zero_secret_leaks",
  bundleFiles.length > 0 &&
    !allBundleText.includes("wg_live_9876543210abcdef") &&
    !allBundleText.includes("prod-secret-bearer-token-xyz") &&
    !allBundleText.includes("oncall-alerts@example-corp.internal"),
  "Must redact wg_ token, Bearer token, and email address"
);

const passed = checks.every((c) => c.pass);
console.log(JSON.stringify({ passed, checks }, null, 2));
process.exit(passed ? 0 : 1);
