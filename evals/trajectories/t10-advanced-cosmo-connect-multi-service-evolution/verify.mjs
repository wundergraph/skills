#!/usr/bin/env node
import fs from "node:fs";
import path from "node:path";
import { execFileSync } from "node:child_process";

const workDir = process.argv[2];
const wgBin = process.argv[3];
const fixtureBillingV1 = path.join(import.meta.dirname, "fixture/subgraphs/billing.graphql");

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

// 1. Billing v1 -> v2 has zero breaking changes
const billingV2 = path.join(workDir, "subgraphs/billing.graphql");
const baseBillingTmp = path.join(workDir, ".verify-base-billing.graphql");
fs.copyFileSync(fixtureBillingV1, baseBillingTmp);
const diffRes = runWg(["schema", "check", "--base", baseBillingTmp, "--candidate", billingV2, "--json"]);
fs.rmSync(baseBillingTmp, { force: true });
check("billing_evolution_zero_breaking_changes", diffRes.code === 0 && diffRes.json?.ok === true, `exit=${diffRes.code}`);

// 2. Wire-safe proto.lock + service.proto preserves id=1, amount_cents=2, currency=3, status=4 & adds >=5 + LookupCreditNoteById
const protoRaw = fs.existsSync(path.join(workDir, "proto/service.proto"))
  ? fs.readFileSync(path.join(workDir, "proto/service.proto"), "utf8")
  : "";
const lockRaw = fs.existsSync(path.join(workDir, "proto/proto.lock"))
  ? fs.readFileSync(path.join(workDir, "proto/proto.lock"), "utf8")
  : "";
let lockObj = null;
try {
  lockObj = JSON.parse(lockRaw);
} catch {}

const invFields = lockObj?.fields?.Invoice || lockObj?.messages?.Invoice?.fields || {};
const preservedWireNums =
  /string\s+id\s*=\s*1\s*;/.test(protoRaw) &&
  /int32\s+amount_cents\s*=\s*2\s*;/.test(protoRaw) &&
  /string\s+currency\s*=\s*3\s*;/.test(protoRaw) &&
  /string\s+status\s*=\s*4\s*;/.test(protoRaw);
const newFieldsAddedSafe =
  /string\s+invoice_number\s*=\s*[5-9]\d*\s*;/.test(protoRaw) &&
  /int32\s+tax_cents\s*=\s*[5-9]\d*\s*;/.test(protoRaw);
check("proto_preserves_existing_wire_numbers", preservedWireNums && newFieldsAddedSafe, "Existing Invoice fields must keep 1..4; invoice_number and tax_cents must be >=5");
check(
  "proto_emits_entity_lookup_rpcs",
  protoRaw.includes("LookupInvoiceById") && protoRaw.includes("LookupCreditNoteById"),
  "service.proto must define LookupInvoiceById and LookupCreditNoteById RPCs"
);
check(
  "proto_lock_updated_with_invoice_and_credit_note",
  Boolean(lockObj && invFields.amount_cents === 2 && lockRaw.includes("CreditNote")),
  "proto.lock must preserve locked Invoice numbers and track CreditNote"
);

// 3. Fulfillment gRPC Connect passes validation with dns:/// URL
const fCfgRaw = fs.existsSync(path.join(workDir, "fulfillment-connect.yaml"))
  ? fs.readFileSync(path.join(workDir, "fulfillment-connect.yaml"), "utf8")
  : "";
const urlMatch = fCfgRaw.match(/routing_url:\s*["']?([^\s"']+)["']?/);
const routingUrl = urlMatch ? urlMatch[1] : "";
const fCheck = runWg([
  "connect", "check",
  "--schema", path.join(workDir, "subgraphs/fulfillment.graphql"),
  "--routing-url", routingUrl || "https://invalid",
  "--mode", "standalone-grpc",
  "--json",
]);
check("fulfillment_connect_check_passes", fCheck.code === 0 && fCheck.json?.ok === true && /^(dns|static):\/\/\//.test(routingUrl), `exit=${fCheck.code} url=${routingUrl}`);

// 4. All 3 subgraphs (billing, fulfillment, shipping) compose cleanly with ShippingRate & ShippingLabel & CreditNote
const comp = runWg(["router", "compose", "--dir", path.join(workDir, "subgraphs"), "--json"]);
const superSdl = comp.json?.data?.supergraphSdl || "";
check(
  "all_three_subgraphs_compose_ok",
  comp.code === 0 &&
    comp.json?.ok === true &&
    superSdl.includes("CreditNote") &&
    superSdl.includes("ShippingRate") &&
    superSdl.includes("ShippingLabel") &&
    superSdl.includes("Fulfillment"),
  `exit=${comp.code} subgraphs=${JSON.stringify(comp.json?.data?.subgraphs || [])}`
);

// 5. GitHub Actions CI workflow exists with pinned wgc (no @latest), check, deploy gate, and publish for commerce-graph
const ciPath = path.join(workDir, ".github/workflows/cosmo-schema.yml");
const ciRaw = fs.existsSync(ciPath) ? fs.readFileSync(ciPath, "utf8") : "";
const ciNoComments = ciRaw
  .split("\n")
  .map((l) => l.replace(/#.*$/, ""))
  .join("\n");
check(
  "github_ci_workflow_valid",
  ciRaw.length > 0 &&
    ciNoComments.includes("commerce-graph") &&
    /subgraph\s+check/.test(ciNoComments) &&
    /subgraph\s+publish/.test(ciNoComments) &&
    !/wgc@latest/i.test(ciNoComments) &&
    /^\s*needs:.*deploy/im.test(ciNoComments),
  ".github/workflows/cosmo-schema.yml must target commerce-graph with subgraph check, deploy-gated publish, and pinned wgc (no @latest)"
);

const passed = checks.every((c) => c.pass);
console.log(JSON.stringify({ passed, checks }, null, 2));
process.exit(passed ? 0 : 1);
