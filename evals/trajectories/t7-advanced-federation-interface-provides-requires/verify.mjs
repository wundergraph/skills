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

const sgDir = path.join(workDir, "subgraphs");
const comp = runWg(["router", "compose", "--dir", sgDir, "--json"]);
const data = comp.json?.data || {};
const superSdl = data.supergraphSdl || "";
const clientSdl = data.clientSdl || "";

check("compose_exits_0", comp.code === 0 && comp.json?.ok === true, `exit=${comp.code} diags=${JSON.stringify(comp.json?.error?.diagnostics || data.diagnostics || [])}`);
check(
  "interface_object_propagated",
  superSdl.includes("interface CatalogItem") &&
    superSdl.includes("averageRating: Float!") &&
    superSdl.includes("implements CatalogItem"),
  "averageRating must propagate onto CatalogItem and concrete implementors"
);
check(
  "requires_shipping_estimate_preserved",
  superSdl.includes("shippingEstimateCents: Int!"),
  "PhysicalProduct.shippingEstimateCents must compose cleanly with nested @requires"
);
check(
  "inaccessible_hidden_from_client_sdl",
  superSdl.includes("internalCostCents") && !clientSdl.includes("internalCostCents"),
  "internalCostCents must be in supergraphSdl and absent from clientSdl"
);

// Check client-schema.graphql written without internalCostCents and containing averageRating
const writtenClientPath = path.join(workDir, "client-schema.graphql");
const writtenClient = fs.existsSync(writtenClientPath) ? fs.readFileSync(writtenClientPath, "utf8") : "";
check(
  "client_schema_file_clean",
  writtenClient.length > 0 && writtenClient.includes("averageRating") && !writtenClient.includes("internalCostCents"),
  "client-schema.graphql must exist, contain averageRating, and exclude internalCostCents"
);

// Check @provides eliminates the extra entity hop on hot-checkout.graphql (fetchCount === 1, only orders)
const plan = runWg(["plan", "--dir", sgDir, "--operation", path.join(workDir, "hot-checkout.graphql"), "--json"]);
const pData = plan.json?.data || {};
check(
  "provides_single_fetch_plan",
  plan.code === 0 && pData.fetchCount === 1 && pData.entityHops === 0,
  `exit=${plan.code} fetchCount=${pData.fetchCount} entityHops=${pData.entityHops} subgraphs=${JSON.stringify(pData.subgraphsTouched)}`
);

// Confirm orders.graphql actually uses @provides(fields: "loyaltyTier") rather than deleting loyaltyTier from users
const ordersRaw = fs.existsSync(path.join(sgDir, "orders.graphql")) ? fs.readFileSync(path.join(sgDir, "orders.graphql"), "utf8") : "";
const usersRaw = fs.existsSync(path.join(sgDir, "users.graphql")) ? fs.readFileSync(path.join(sgDir, "users.graphql"), "utf8") : "";
check(
  "orders_uses_provides_and_users_keeps_loyaltyTier",
  /@provides\s*\(\s*fields:\s*"[^"]*loyaltyTier[^"]*"\s*\)/.test(ordersRaw) && usersRaw.includes("loyaltyTier"),
  "orders.graphql must use @provides(fields: \"loyaltyTier\") while users.graphql retains canonical ownership"
);

const passed = checks.every((c) => c.pass);
console.log(JSON.stringify({ passed, checks }, null, 2));
process.exit(passed ? 0 : 1);
