#!/usr/bin/env node
import fs from "node:fs";
import path from "node:path";
import { execFileSync } from "node:child_process";

const workDir = process.argv[2];
const wgBin = process.argv[3];
const fixtureDir = path.join(import.meta.dirname, "fixture");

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

// 1. Subgraphs compose cleanly
const comp = runWg(["router", "compose", "--dir", path.join(workDir, "subgraphs"), "--json"]);
check("subgraphs_compose_ok", comp.code === 0 && comp.json?.ok === true, `exit=${comp.code} diags=${JSON.stringify(comp.json?.data?.diagnostics || [])}`);

// 2. Plan diff vs baseline fixture proves fetch count improved (fetchDelta < 0)
const baseSubgraphsTmp = path.join(workDir, ".verify-base-subgraphs");
fs.cpSync(path.join(fixtureDir, "subgraphs"), baseSubgraphsTmp, { recursive: true });
const pd = runWg([
  "plan", "diff",
  "--dir", baseSubgraphsTmp,
  "--override", `orders=${path.join(workDir, "subgraphs", "orders.graphql")}`,
  "--operation", path.join(workDir, "query.graphql"),
  "--json",
]);
fs.rmSync(baseSubgraphsTmp, { recursive: true, force: true });
const diffItem = pd.json?.data?.items?.[0] || {};
const fetchDelta = diffItem.fetchDelta ?? 0;
check("plan_diff_improved", pd.code === 0 && fetchDelta < 0, `exit=${pd.code} fetchDelta=${fetchDelta} verdict=${diffItem.verdict}`);

// 3. EDFS validation passes with 0 errors and 0 non-null subscription warnings
const edfs = runWg([
  "edfs", "validate",
  "--schema", path.join(workDir, "notifications.graphql"),
  "--router-config", path.join(workDir, "router-config.yaml"),
  "--json",
]);
const edfsWarns = edfs.json?.data?.warnings || [];
check("edfs_validate_ok", edfs.code === 0 && edfs.json?.ok === true, `exit=${edfs.code} diags=${JSON.stringify(edfs.json?.data?.diagnostics || [])}`);
check(
  "edfs_no_nullable_subscription_root_warning",
  !edfsWarns.some((w) => w.rule === "EDFS_NULLABLE_SUBSCRIPTION_ROOT"),
  JSON.stringify(edfsWarns)
);

// 4. Router config validates cleanly
const rcfg = runWg([
  "router", "config", "validate",
  "--file", path.join(workDir, "router-config.yaml"),
  "--json",
]);
check("router_config_valid", rcfg.code === 0 && rcfg.json?.ok === true, `exit=${rcfg.code} diags=${JSON.stringify(rcfg.json?.data?.diagnostics || [])}`);

const passed = checks.every((c) => c.pass);
console.log(JSON.stringify({ passed, checks }, null, 2));
process.exit(passed ? 0 : 1);
