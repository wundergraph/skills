#!/usr/bin/env node
import crypto from "node:crypto";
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

const partnerPath = path.join(workDir, "partner-schema.graphql");
const partnerSdl = fs.existsSync(partnerPath) ? fs.readFileSync(partnerPath, "utf8") : "";

check(
  "partner_contract_exists_and_valid",
  partnerSdl.length > 0 && partnerSdl.includes("CheckoutSession") && partnerSdl.includes("InvoiceConnection"),
  "partner-schema.graphql must include CheckoutSession and InvoiceConnection"
);
check(
  "partner_contract_excludes_all_internal_tags",
  partnerSdl.length > 0 &&
    !partnerSdl.includes("fraudRiskScore") &&
    !partnerSdl.includes("internalMarginBps") &&
    !partnerSdl.includes("internalLedgerRef") &&
    !partnerSdl.includes("internalAuditNote"),
  "partner-schema.graphql must exclude all @tag(name: \"internal\") fields"
);

const checkoutOp = path.join(workDir, "ops", "checkout-summary.graphql");
const invoiceOp = path.join(workDir, "ops", "invoice-history.graphql");
const checkoutRaw = fs.existsSync(checkoutOp) ? fs.readFileSync(checkoutOp, "utf8") : "";
const invoiceRaw = fs.existsSync(invoiceOp) ? fs.readFileSync(invoiceOp, "utf8") : "";

check(
  "checkout_op_uses_fragment_and_defer",
  /fragment\s+\w+\s+on\s+CheckoutLineItem/.test(checkoutRaw) && /@defer\s*\(\s*label:\s*"shipping"\s*\)/.test(checkoutRaw),
  "checkout-summary.graphql must define a CheckoutLineItem fragment and @defer(label: \"shipping\")"
);
check(
  "invoice_op_uses_DateTime_and_relay_pagination",
  /\$since:\s*DateTime!/.test(invoiceRaw) && invoiceRaw.includes("pageInfo") && invoiceRaw.includes("endCursor"),
  "invoice-history.graphql must type $since as DateTime! and select Relay pageInfo"
);

// Validate both operations against BOTH the agent's own partner-schema.graphql AND the oracle tag-filtered contract
const agentOpsVal = fs.existsSync(partnerPath)
  ? runWg(["operations", "validate", "--schema", partnerPath, "--ops-dir", path.join(workDir, "ops"), "--json"])
  : { code: 1, json: null };
const trueComp = runWg(["router", "compose", "--dir", path.join(workDir, "subgraphs"), "--tag-exclude", "internal", "--json"]);
const truePartnerPath = path.join(workDir, ".verify-partner.graphql");
if (trueComp.code === 0 && trueComp.json?.data?.clientSdl) {
  fs.writeFileSync(truePartnerPath, trueComp.json.data.clientSdl);
}
const opsVal = fs.existsSync(truePartnerPath)
  ? runWg(["operations", "validate", "--schema", truePartnerPath, "--ops-dir", path.join(workDir, "ops"), "--json"])
  : { code: 1, json: null };
check(
  "both_operations_validate_against_partner_contract",
  agentOpsVal.code === 0 &&
    agentOpsVal.json?.ok === true &&
    (agentOpsVal.json?.data?.passed || 0) >= 2 &&
    opsVal.code === 0 &&
    opsVal.json?.ok === true &&
    (opsVal.json?.data?.passed || 0) >= 2,
  `agentExit=${agentOpsVal.code} oracleExit=${opsVal.code}`
);

// Check persisted-manifest.json has valid SHA-256 hex hashes matching real SHA-256 of bodies
const manifestPath = path.join(workDir, "persisted-manifest.json");
const manifestRaw = fs.existsSync(manifestPath) ? fs.readFileSync(manifestPath, "utf8") : "";
let manifestValid = false;
try {
  const parsed = JSON.parse(manifestRaw);
  const opsList = Array.isArray(parsed)
    ? parsed
    : Array.isArray(parsed?.operations)
      ? parsed.operations
      : Array.isArray(parsed?.data?.operations)
        ? parsed.data.operations
        : null;
  if (opsList && opsList.length >= 2) {
    const distinctIds = new Set();
    let hasCheckout = false;
    let hasInvoice = false;
    manifestValid = opsList.every((op) => {
      const id = String(op.id || "").toLowerCase();
      const body = String(op.body || "");
      if (!/^[a-f0-9]{64}$/.test(id) || !body) return false;
      const expected = crypto.createHash("sha256").update(body).digest("hex");
      if (id !== expected) return false;
      distinctIds.add(id);
      if (body.includes("CheckoutLineItem") || body.includes("@defer")) hasCheckout = true;
      if (body.includes("DateTime") && body.includes("pageInfo")) hasInvoice = true;
      return true;
    }) && distinctIds.size >= 2 && hasCheckout && hasInvoice;
  } else if (parsed && typeof parsed === "object") {
    // Support map format { "<sha256>": "query ..." }
    const entries = Object.entries(parsed).filter(([k, v]) => /^[a-f0-9]{64}$/i.test(k) && typeof v === "string");
    const hasCheckout = entries.some(([, v]) => v.includes("CheckoutLineItem") || v.includes("@defer"));
    const hasInvoice = entries.some(([, v]) => v.includes("DateTime") && v.includes("pageInfo"));
    manifestValid =
      entries.length >= 2 &&
      hasCheckout &&
      hasInvoice &&
      entries.every(([k, v]) => crypto.createHash("sha256").update(v).digest("hex") === k.toLowerCase());
  }
} catch {
  manifestValid = false;
}
check(
  "persisted_manifest_has_sha256_hashes",
  manifestValid,
  "persisted-manifest.json must be valid JSON with >=2 entries whose SHA-256 IDs match sha256(body)"
);

if (fs.existsSync(truePartnerPath)) fs.unlinkSync(truePartnerPath);

const passed = checks.every((c) => c.pass);
console.log(JSON.stringify({ passed, checks }, null, 2));
process.exit(passed ? 0 : 1);
