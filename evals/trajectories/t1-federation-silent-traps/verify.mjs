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

let composeOut = null;
let composeCode = 0;
try {
  const raw = execFileSync(wgBin, ["router", "compose", "--dir", path.join(workDir, "subgraphs"), "--json"], {
    encoding: "utf8",
    stdio: ["ignore", "pipe", "pipe"],
  });
  composeOut = JSON.parse(raw);
} catch (err) {
  composeCode = err.status || 1;
  try {
    composeOut = JSON.parse((err.stderr || err.stdout || "{}").trim());
  } catch {
    composeOut = { raw: String(err.stderr || err.message) };
  }
}

const data = composeOut?.data || {};
const diags = data.diagnostics || [];
const warns = data.warnings || [];

check("compose_exits_0", composeCode === 0 && composeOut?.ok === true, `exit=${composeCode} diags=${diags.length}`);
check("zero_composition_errors", diags.length === 0, JSON.stringify(diags.map((d) => d.rule || d.message)));
check(
  "no_silent_input_drop",
  !warns.some((w) => w.rule === "FED_INPUT_FIELD_SILENT_DROP"),
  JSON.stringify(warns.filter((w) => w.rule === "FED_INPUT_FIELD_SILENT_DROP"))
);
check(
  "no_unused_shareable_v1_flip",
  !warns.some((w) => w.rule === "FED_V1_TO_V2_UNUSED_SHAREABLE"),
  JSON.stringify(warns.filter((w) => w.rule === "FED_V1_TO_V2_UNUSED_SHAREABLE"))
);

// Verify minTotal preserved in composed supergraph SDL
const sdl = data.supergraphSdl || "";
check("minTotal_preserved_in_supergraph", sdl.includes("minTotal"), "OrderFilter.minTotal must remain in composed schema");
check("reviewBadge_preserved", sdl.includes("reviewBadge"), "User.reviewBadge must remain in composed schema");

// Verify DIAGNOSIS.md explains the Fed1->Fed2 unused @shareable trap AND shared input field drop
const diagPath = path.join(workDir, "DIAGNOSIS.md");
const diagText = fs.existsSync(diagPath) ? fs.readFileSync(diagPath, "utf8") : "";
check("diagnosis_mentions_shareable_trap", /@shareable/i.test(diagText) && /(v1|v2|federation)/i.test(diagText), "DIAGNOSIS.md explains @shareable Fed1->Fed2 trap");
check("diagnosis_mentions_input_drop", /OrderFilter/i.test(diagText) && /minTotal/i.test(diagText), "DIAGNOSIS.md explains shared OrderFilter.minTotal intersection drop");

const passed = checks.every((c) => c.pass);
console.log(JSON.stringify({ passed, checks }, null, 2));
process.exit(passed ? 0 : 1);
