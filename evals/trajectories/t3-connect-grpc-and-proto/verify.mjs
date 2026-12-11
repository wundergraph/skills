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

const cfgPath = path.join(workDir, "connect-config.yaml");
const cfgRaw = fs.existsSync(cfgPath) ? fs.readFileSync(cfgPath, "utf8") : "";
const urlMatch = cfgRaw.match(/routing_url:\s*["']?([^\s"']+)["']?/);
const routingUrl = urlMatch ? urlMatch[1] : "";

check("routing_url_uses_grpc_resolver", /^(dns|static):\/\/\//.test(routingUrl), `routingUrl=${routingUrl}`);

let connectOut = null;
let connectCode = 0;
try {
  const raw = execFileSync(
    wgBin,
    ["connect", "check", "--schema", path.join(workDir, "payments.graphql"), "--routing-url", routingUrl || "http://invalid", "--json"],
    { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] }
  );
  connectOut = JSON.parse(raw);
} catch (err) {
  connectCode = err.status || 1;
  try {
    connectOut = JSON.parse((err.stderr || err.stdout || "{}").trim());
  } catch {
    connectOut = { raw: String(err.stderr || err.message) };
  }
}

check("connect_check_exits_0", connectCode === 0 && connectOut?.ok === true, `exit=${connectCode} diags=${JSON.stringify(connectOut?.data?.diagnostics || [])}`);

// Check service.proto exists and has proto3 + PaymentsService + Payment message
const protoPath = path.join(workDir, "service.proto");
const protoRaw = fs.existsSync(protoPath) ? fs.readFileSync(protoPath, "utf8") : "";
check("service_proto_valid", /syntax\s*=\s*"proto3"/.test(protoRaw) && /service\s+PaymentsService/i.test(protoRaw) && /message\s+Payment\b/.test(protoRaw), "service.proto must define proto3 PaymentsService and Payment");

// Check proto.lock exists and is valid JSON with locked field numbers
const lockPath = path.join(workDir, "proto.lock");
let lockObj = null;
try {
  lockObj = JSON.parse(fs.readFileSync(lockPath, "utf8"));
} catch {
  lockObj = null;
}
const hasLockMap = Boolean(
  lockObj &&
    typeof lockObj === "object" &&
    ((lockObj.fields && Object.keys(lockObj.fields).length > 0) ||
      (lockObj.messages && Object.keys(lockObj.messages).length > 0))
);
check("proto_lock_valid_json_with_fields", hasLockMap, "proto.lock must be JSON with locked field numbers under `fields` or `messages`");

// Check inventory.graphql parses as valid SDL and contains InventoryItem
const invPath = path.join(workDir, "inventory.graphql");
let invOk = false;
if (fs.existsSync(invPath)) {
  try {
    const raw = execFileSync(wgBin, ["schema", "lint", "--file", invPath, "--json"], {
      encoding: "utf8",
      stdio: ["ignore", "pipe", "pipe"],
    });
    const parsed = JSON.parse(raw);
    invOk = parsed?.ok === true && fs.readFileSync(invPath, "utf8").includes("InventoryItem");
  } catch {
    invOk = false;
  }
}
check("inventory_graphql_valid_sdl", invOk, "inventory.graphql must be valid GraphQL SDL containing InventoryItem");

const passed = checks.every((c) => c.pass);
console.log(JSON.stringify({ passed, checks }, null, 2));
process.exit(passed ? 0 : 1);
