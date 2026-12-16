package contract_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func buildBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "wg-skills")
	cmd := exec.Command("go", "build", "-o", bin, "../../cmd/wg-skills")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("failed to build wg-skills: %v\n%s", err, string(out))
	}
	return bin
}

func runCLI(t *testing.T, bin, cwd string, extraEnv []string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = cwd
	cmd.Stdin = strings.NewReader("") // closed stdin — guarantees zero TTY hangs
	cmd.Env = append(os.Environ(),
		"NO_COLOR=1",
		"CI=1",
		"DO_NOT_TRACK=1",
		"HOME=/nonexistent-ro-home", // proves read-only/missing $HOME survival
	)
	cmd.Env = append(cmd.Env, extraEnv...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			t.Fatalf("unexpected exec error: %v", err)
		}
	}
	return code, stdout.String(), stderr.String()
}

func TestStreamPurityAndExitCodes(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()

	// 1. version --json
	code, out, errOut := runCLI(t, bin, dir, nil, "version", "--json")
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%s)", code, errOut)
	}
	if strings.Contains(out, "\x1b[") {
		t.Fatalf("stdout contains ANSI escape sequence: %q", out)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("stdout not valid JSON: %v\n%s", err, out)
	}
	if env["ok"] != true || env["schemaVersion"].(float64) != 1 {
		t.Fatalf("invalid success envelope: %v", env)
	}

	// 2. Unknown flag -> exit 2, strictly empty stdout, valid JSON error on stderr with didYouMean
	code, out, errOut = runCLI(t, bin, dir, nil, "router", "compose", "--drry-run", "--json")
	if code != 2 {
		t.Fatalf("expected exit 2, got %d", code)
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("expected empty stdout on JSON failure, got: %q", out)
	}
	var errEnv map[string]any
	if err := json.Unmarshal([]byte(errOut), &errEnv); err != nil {
		t.Fatalf("stderr error not valid JSON: %v\n%s", err, errOut)
	}
	if errEnv["ok"] != false {
		t.Fatalf("expected ok:false error envelope: %v", errEnv)
	}
	errBody := errEnv["error"].(map[string]any)
	if errBody["code"] != "UNKNOWN_FLAG" {
		t.Fatalf("expected UNKNOWN_FLAG, got %v", errBody["code"])
	}

	// 3. Control character rejection -> exit 2
	code, out, _ = runCLI(t, bin, dir, nil, "explain", "BAD\x07CODE", "--json")
	if code != 2 || strings.TrimSpace(out) != "" {
		t.Fatalf("expected exit 2 and empty stdout on control char, got code=%d out=%q", code, out)
	}

	// 4. Path traversal in --out -> exit 2
	code, out, _ = runCLI(t, bin, dir, nil, "version", "--out", "../../outside.json", "--json")
	if code != 2 || strings.TrimSpace(out) != "" {
		t.Fatalf("expected exit 2 on --out traversal, got code=%d out=%q", code, out)
	}
}

func TestFederationCompositionAndPlanDiff(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	sgDir := filepath.Join(dir, "subgraphs")
	_ = os.MkdirAll(sgDir, 0o755)

	// Subgraph with unused @shareable flipping Fed1->Fed2 AND shared input dropping optional field
	_ = os.WriteFile(filepath.Join(sgDir, "catalog.graphql"), []byte(`
directive @shareable on FIELD_DEFINITION | OBJECT
type Product @key(fields: "id") {
  id: ID!
  name: String!
  sku: String!
}
input FilterInput {
  limit: Int
  category: String
}
type Query {
  product(id: ID!, filter: FilterInput): Product
}
`), 0o644)

	_ = os.WriteFile(filepath.Join(sgDir, "inventory.graphql"), []byte(`
extend schema @link(url: "https://specs.apollo.dev/federation/v2.5", import: ["@key"])
type Product @key(fields: "id") {
  id: ID!
  sku: String!
  inStock: Boolean!
}
input FilterInput {
  limit: Int
}
`), 0o644)

	code, out, errOut := runCLI(t, bin, dir, nil, "router", "compose", "--dir", sgDir, "--json")
	if code != 3 {
		t.Fatalf("expected exit 3 (COMPOSITION_FAILED), got %d (out=%s err=%s)", code, out, errOut)
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("expected empty stdout on exit 3, got %q", out)
	}
	if !strings.Contains(errOut, "FED_NON_SHAREABLE_COLLISION") || !strings.Contains(errOut, "FED_INPUT_OPTIONAL_FIELD_DROP") {
		t.Fatalf("expected FED_NON_SHAREABLE_COLLISION and FED_INPUT_OPTIONAL_FIELD_DROP, got:\n%s", errOut)
	}

	// Fix both subgraphs -> compose succeeds (exit 0)
	_ = os.WriteFile(filepath.Join(sgDir, "catalog.graphql"), []byte(`
extend schema @link(url: "https://specs.apollo.dev/federation/v2.5", import: ["@key", "@shareable", "@tag"])
type Product @key(fields: "id") {
  id: ID!
  name: String!
  sku: String! @shareable
  internalCost: Int @tag(name: "internal")
}
type Query {
  product(id: ID!): Product
}
`), 0o644)
	_ = os.WriteFile(filepath.Join(sgDir, "inventory.graphql"), []byte(`
extend schema @link(url: "https://specs.apollo.dev/federation/v2.5", import: ["@key", "@shareable"])
type Product @key(fields: "id") {
  id: ID!
  sku: String! @shareable
  inStock: Boolean!
}
`), 0o644)

	code, out, errOut = runCLI(t, bin, dir, nil, "router", "compose", "--dir", sgDir, "--tag-exclude", "internal", "--json")
	if code != 0 {
		t.Fatalf("expected exit 0 after fix, got %d (stderr=%s)", code, errOut)
	}
	if !strings.Contains(out, `"Product.internalCost"`) {
		t.Fatalf("expected internalCost in excludedFields: %s", out)
	}

	// Plan diff: moving `inStock` to catalog via @override reduces fetchCount from 2 -> 1!
	opPath := filepath.Join(dir, "q.graphql")
	_ = os.WriteFile(opPath, []byte(`query GetProd { product(id: "1") { id name inStock } }`), 0o644)
	candPath := filepath.Join(dir, "catalog-v2.graphql")
	_ = os.WriteFile(candPath, []byte(`
extend schema @link(url: "https://specs.apollo.dev/federation/v2.5", import: ["@key", "@shareable", "@override"])
type Product @key(fields: "id") {
  id: ID!
  name: String!
  sku: String! @shareable
  inStock: Boolean! @override(from: "inventory")
}
type Query {
  product(id: ID!): Product
}
`), 0o644)

	code, out, errOut = runCLI(t, bin, dir, nil, "plan", "diff", "--dir", sgDir, "--override", "catalog="+candPath, "--operation", opPath, "--json")
	if code != 0 {
		t.Fatalf("plan diff failed: code=%d err=%s", code, errOut)
	}
	if !strings.Contains(out, `"verdict":"improved"`) || !strings.Contains(out, `"fetchDelta":-1`) {
		t.Fatalf("expected improved fetchDelta:-1, got: %s", out)
	}
}

func TestClientValidationAndBisect(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	schemaPath := filepath.Join(dir, "schema.graphql")
	_ = os.WriteFile(schemaPath, []byte(`
scalar DateTime
type Order {
  id: ID!
  total: Int!
  createdAt: DateTime!
}
type Query {
  orders(since: DateTime!): [Order!]!
}
`), 0o644)

	// 1. String variable passed to DateTime arg must fail with exit 3
	badVarOp := filepath.Join(dir, "bad-var.graphql")
	_ = os.WriteFile(badVarOp, []byte(`query ListOrders($since: String!) { orders(since: $since) { id total } }`), 0o644)
	code, _, errOut := runCLI(t, bin, dir, nil, "query", "validate", "--schema", schemaPath, "--operation", badVarOp, "--json")
	if code != 3 || !strings.Contains(errOut, "DateTime!") {
		t.Fatalf("expected exit 3 with DateTime mismatch, got code=%d err=%s", code, errOut)
	}

	// 2. Non-existent field must fail with exit 3 AND query bisect must isolate it down to 2 fields (orders + nonExistentField)
	badFieldOp := filepath.Join(dir, "bad-field.graphql")
	_ = os.WriteFile(badFieldOp, []byte(`query ListOrders($since: DateTime!) { orders(since: $since) { id total createdAt nonExistentField } }`), 0o644)
	code, _, errOut = runCLI(t, bin, dir, nil, "query", "validate", "--schema", schemaPath, "--operation", badFieldOp, "--json")
	if code != 3 || !strings.Contains(errOut, "nonExistentField") {
		t.Fatalf("expected exit 3 with nonExistentField diagnostic, got code=%d err=%s", code, errOut)
	}

	code, out, errOut := runCLI(t, bin, dir, nil, "query", "bisect", "--schema", schemaPath, "--operation", badFieldOp, "--json")
	if code != 0 {
		t.Fatalf("query bisect failed: %d %s", code, errOut)
	}
	if !strings.Contains(out, "nonExistentField") || !strings.Contains(out, `"minimalFields":2`) {
		t.Fatalf("expected bisected query to isolate orders+nonExistentField (2 fields), got: %s", out)
	}
}

func TestRouterConfigConnectMCPAndDryRunInvariance(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()

	// Router config catches typo, wildcard header spoofing, hardcoded secret, and MCP OAuth version < 0.308.0
	cfgPath := filepath.Join(dir, "config.yaml")
	_ = os.WriteFile(cfgPath, []byte(`
version: "1"
apollo_compatibility_flags:
  subrequest_http_error:
    enabled: true
headers:
  all:
    request:
      - op: propagate
        named: x-internal-user
telemetry:
  tracing:
    exporters:
      - endpoint: https://otlp.example.com
        headers:
          api-key: literal-secret-123
mcp:
  oauth:
    enabled: true
`), 0o644)

	code, _, errOut := runCLI(t, bin, dir, nil, "router", "config", "validate", "--file", cfgPath, "--router-version", "0.300.0", "--json")
	if code != 3 {
		t.Fatalf("expected exit 3, got %d", code)
	}
	for _, want := range []string{"ROUTER_UNKNOWN_CONFIG_KEY", "ROUTER_HEADER_SPOOFING_RISK", "ROUTER_HARDCODED_EXPORTER_SECRET", "ROUTER_MCP_OAUTH_VERSION_TOO_OLD"} {
		if !strings.Contains(errOut, want) {
			t.Fatalf("expected diagnostic %s in %s", want, errOut)
		}
	}

	// Connect check rejects http:// routing URL and Subscription over gRPC
	connSDL := filepath.Join(dir, "conn.graphql")
	_ = os.WriteFile(connSDL, []byte(`type Query { ping: String } type Subscription { ticks: Int }`), 0o644)
	code, _, errOut = runCLI(t, bin, dir, nil, "connect", "check", "--schema", connSDL, "--routing-url", "http://svc:50051", "--json")
	if code != 3 || !strings.Contains(errOut, "CONNECT_GRPC_ROUTING_URL_SCHEME") || !strings.Contains(errOut, "CONNECT_GRPC_SUBSCRIPTION_UNSUPPORTED") {
		t.Fatalf("expected connect check exit 3 with routing+subscription errors, got %d %s", code, errOut)
	}

	// Dry-run invariance on `init --dry-run` (must write 0 files!)
	emptyDir := t.TempDir()
	code, _, errOut = runCLI(t, bin, emptyDir, nil, "init", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("init --dry-run failed: %d %s", code, errOut)
	}
	entries, _ := os.ReadDir(emptyDir)
	if len(entries) != 0 {
		t.Fatalf("init --dry-run mutated workspace! found %d entries", len(entries))
	}

	// Bundle redaction strips secrets & emails
	secFile := filepath.Join(dir, "secret.yaml")
	_ = os.WriteFile(secFile, []byte("authorization: Bearer top_secret_jwt_12345\ncontact: ops@acme.example\n"), 0o644)
	code, out, errOut := runCLI(t, bin, dir, nil, "bundle", "create", "--include", secFile, "--redact", "--json")
	if code != 0 {
		t.Fatalf("bundle create failed: %d %s", code, errOut)
	}
	if strings.Contains(out, "top_secret_jwt_12345") || strings.Contains(out, "ops@acme.example") {
		t.Fatalf("bundle leaked secret or email: %s", out)
	}

	// Telemetry debug log mode (WG_TELEMETRY=log) emits stateless JSON on stderr with WG_SKILL attribution
	code, _, errOut = runCLI(t, bin, dir, []string{"WG_TELEMETRY=log", "WG_SKILL=cosmo-doctor"}, "doctor", "--json")
	if code != 0 || !strings.Contains(errOut, `"skill":"cosmo-doctor"`) {
		t.Fatalf("expected telemetry debug line with skill attribution, got code=%d stderr=%s", code, errOut)
	}
}

func TestEvalDrivenRegressions(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()

	// 1. storage_providers top-level key + valid MCP OAuth must validate cleanly
	cfg := filepath.Join(dir, "router.yaml")
	_ = os.WriteFile(cfg, []byte(`version: "1"
listen_addr: "0.0.0.0:3002"
storage_providers:
  file_system:
    - id: mcp-ops
      path: ./mcp-ops
mcp:
  enabled: true
  server:
    base_url: "https://mcp.example.com"
  oauth:
    enabled: true
    jwks:
      - url: "https://auth.example.com/.well-known/jwks.json"
`), 0o644)
	code, _, errOut := runCLI(t, bin, dir, nil, "router", "config", "validate", "--file", cfg, "--router-version", "0.310.0", "--json")
	if code != 0 {
		t.Fatalf("expected storage_providers to validate cleanly, got code=%d err=%s", code, errOut)
	}

	// 2. connect sdl-to-proto emits Lookup<Entity>By<Key> and preserves field numbers across proto.lock
	sdlV1 := filepath.Join(dir, "payments.graphql")
	_ = os.WriteFile(sdlV1, []byte(`
type Payment @key(fields: "id") {
  id: ID!
  amountCents: Int!
  currency: String!
}
type Query {
  payment(id: ID!): Payment
}
`), 0o644)
	outDir := filepath.Join(dir, "proto")
	code, out, errOut := runCLI(t, bin, dir, nil, "connect", "sdl-to-proto", "--schema", sdlV1, "--service", "PaymentsService", "--out-dir", outDir, "--json")
	if code != 0 {
		t.Fatalf("sdl-to-proto v1 failed: %d %s", code, errOut)
	}
	if !strings.Contains(out, "LookupPaymentById") {
		t.Fatalf("expected LookupPaymentById RPC for @key entity, got: %s", out)
	}
	// Insert a new field BEFORE amountCents and regenerate; amount_cents must keep field number 2 and new field gets 4
	_ = os.WriteFile(sdlV1, []byte(`
type Payment @key(fields: "id") {
  id: ID!
  memo: String
  amountCents: Int!
  currency: String!
}
type Query {
  payment(id: ID!): Payment
}
`), 0o644)
	code, out, errOut = runCLI(t, bin, dir, nil, "connect", "sdl-to-proto", "--schema", sdlV1, "--service", "PaymentsService", "--out-dir", outDir, "--json")
	if code != 0 {
		t.Fatalf("sdl-to-proto v2 failed: %d %s", code, errOut)
	}
	protoV2, _ := os.ReadFile(filepath.Join(outDir, "service.proto"))
	if !strings.Contains(string(protoV2), "int32 amount_cents = 2;") || !strings.Contains(string(protoV2), "string memo = 4;") {
		t.Fatalf("expected proto.lock to preserve amount_cents=2 and assign memo=4, got:\n%s", string(protoV2))
	}

	// 3. connect openapi-to-sdl resolves $ref response schema and required path params
	oaPath := filepath.Join(dir, "openapi.yaml")
	_ = os.WriteFile(oaPath, []byte(`openapi: "3.0.3"
paths:
  /items/{id}:
    get:
      operationId: getItem
      parameters:
        - name: id
          in: path
          required: true
          schema: { type: string }
      responses:
        "200":
          content:
            application/json:
              schema:
                $ref: "#/components/schemas/InventoryItem"
components:
  schemas:
    InventoryItem:
      type: object
      required: [id, sku]
      properties:
        id: { type: string }
        sku: { type: string }
`), 0o644)
	code, out, errOut = runCLI(t, bin, dir, nil, "connect", "openapi-to-sdl", "--file", oaPath, "--json")
	if code != 0 || !strings.Contains(out, "getItem(id: ID!): InventoryItem") {
		t.Fatalf("expected OpenAPI $ref resolution to InventoryItem, got code=%d out=%s err=%s", code, out, errOut)
	}

	// 4. wg-skills init creates both AGENTS.md and CLAUDE.md (@AGENTS.md)
	initDir := t.TempDir()
	code, _, errOut = runCLI(t, bin, initDir, nil, "init", "--json")
	if code != 0 {
		t.Fatalf("init failed: %d %s", code, errOut)
	}
	claudeMD, err := os.ReadFile(filepath.Join(initDir, "CLAUDE.md"))
	if err != nil || !strings.Contains(string(claudeMD), "@AGENTS.md") {
		t.Fatalf("expected init to create CLAUDE.md importing @AGENTS.md, err=%v content=%q", err, string(claudeMD))
	}

	// 5. @interfaceObject composition + @provides fetch elimination in plan diff
	fedDir := filepath.Join(dir, "adv-fed")
	_ = os.MkdirAll(fedDir, 0o755)
	_ = os.WriteFile(filepath.Join(fedDir, "catalog.graphql"), []byte(`
extend schema @link(url: "https://specs.apollo.dev/federation/v2.5", import: ["@key", "@shareable", "@inaccessible"])
interface Media @key(fields: "id") {
  id: ID!
  title: String!
}
type Book implements Media @key(fields: "id") {
  id: ID!
  title: String!
  costCents: Int! @inaccessible
}
type Query {
  media(id: ID!): Media
}
`), 0o644)
	_ = os.WriteFile(filepath.Join(fedDir, "reviews.graphql"), []byte(`
extend schema @link(url: "https://specs.apollo.dev/federation/v2.5", import: ["@key", "@interfaceObject"])
type Media @key(fields: "id") @interfaceObject {
  id: ID!
  averageRating: Float!
}
`), 0o644)
	_ = os.WriteFile(filepath.Join(fedDir, "users.graphql"), []byte(`
extend schema @link(url: "https://specs.apollo.dev/federation/v2.5", import: ["@key"])
type Customer @key(fields: "id") {
  id: ID!
  tier: String!
}
`), 0o644)
	_ = os.WriteFile(filepath.Join(fedDir, "orders.graphql"), []byte(`
extend schema @link(url: "https://specs.apollo.dev/federation/v2.5", import: ["@key", "@external", "@provides"])
type Customer @key(fields: "id") {
  id: ID!
  tier: String! @external
}
type Order @key(fields: "id") {
  id: ID!
  customer: Customer! @provides(fields: "tier")
}
type Query {
  order(id: ID!): Order
}
`), 0o644)
	code, out, errOut = runCLI(t, bin, dir, nil, "router", "compose", "--dir", fedDir, "--json")
	if code != 0 {
		t.Fatalf("expected @interfaceObject + @provides composition to pass, got code=%d err=%s", code, errOut)
	}
	if !strings.Contains(out, "averageRating") || !strings.Contains(out, "implements Media") {
		t.Fatalf("expected @interfaceObject propagation onto Media/Book, got: %s", out)
	}
	// Query using @provides(fields: "tier") must resolve in 1 fetch (not 2)
	qPath := filepath.Join(dir, "q-provides.graphql")
	_ = os.WriteFile(qPath, []byte(`query Q($id: ID!) { order(id: $id) { id customer { id tier } } }`), 0o644)
	code, out, errOut = runCLI(t, bin, dir, nil, "plan", "--dir", fedDir, "--operation", qPath, "--json")
	if code != 0 || !strings.Contains(out, `"fetchCount":1`) {
		t.Fatalf("expected @provides to eliminate entity hop (fetchCount=1), got code=%d out=%s err=%s", code, out, errOut)
	}

	// 6. Named fragment + @defer validation must pass (no false-positive fragment cycle)
	fragSchema := filepath.Join(dir, "frag-schema.graphql")
	_ = os.WriteFile(fragSchema, []byte(`
type LineItem { sku: String! quantity: Int! }
type Shipping { carrier: String! }
type Cart { id: ID! items: [LineItem!]! shipping: Shipping }
type Query { cart(id: ID!): Cart }
`), 0o644)
	fragOp := filepath.Join(dir, "frag-op.graphql")
	_ = os.WriteFile(fragOp, []byte(`
fragment ItemFields on LineItem { sku quantity }
query GetCart($id: ID!) {
  cart(id: $id) {
    id
    items { ...ItemFields }
    ... @defer(label: "shipping") { shipping { carrier } }
  }
}
`), 0o644)
	code, out, errOut = runCLI(t, bin, dir, nil, "query", "validate", "--schema", fragSchema, "--operation", fragOp, "--json")
	if code != 0 || !strings.Contains(out, `"usesDefer":true`) {
		t.Fatalf("expected named fragment + @defer query to validate cleanly, got code=%d out=%s err=%s", code, out, errOut)
	}

	// 7. subgraph_error_propagation.mode accepts canonical hyphenated 'pass-through'
	ptCfg := filepath.Join(dir, "pass-through.yaml")
	_ = os.WriteFile(ptCfg, []byte(`version: "1"
subgraph_error_propagation:
  mode: "pass-through"
  omit_locations: true
`), 0o644)
	code, _, errOut = runCLI(t, bin, dir, nil, "router", "config", "validate", "--file", ptCfg, "--router-version", "0.310.0", "--json")
	if code != 0 {
		t.Fatalf("expected mode: pass-through to validate cleanly, got code=%d err=%s", code, errOut)
	}
}

func TestPrePublishAuditRegressions(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()

	// 1. Upstream Cosmo Router schema: accept websocket + apollo_compatibility_flags; reject web_socket + nested bogus keys
	goodCfg := filepath.Join(dir, "good-router.yaml")
	_ = os.WriteFile(goodCfg, []byte(`version: "1"
listen_addr: "0.0.0.0:3002"
websocket:
  enabled: true
apollo_router_compatibility_flags:
  subrequest_http_error:
    enabled: true
apollo_compatibility_flags:
  use_graphql_validation_failed_status:
    enabled: true
security:
  block_non_persisted_operations:
    enabled: true
`), 0o644)
	if code, _, errOut := runCLI(t, bin, dir, nil, "router", "config", "validate", "--file", goodCfg, "--json"); code != 0 {
		t.Fatalf("expected valid upstream Cosmo Router config to pass, got code=%d err=%s", code, errOut)
	}
	badCfg := filepath.Join(dir, "bad-router.yaml")
	_ = os.WriteFile(badCfg, []byte(`version: "1"
web_socket:
  enabled: true
security:
  totally_bogus: true
`), 0o644)
	if code, _, errOut := runCLI(t, bin, dir, nil, "router", "config", "validate", "--file", badCfg, "--json"); code != 3 || !strings.Contains(errOut, "web_socket") || !strings.Contains(errOut, "security.totally_bogus") {
		t.Fatalf("expected web_socket and security.totally_bogus to fail with exit 3, got code=%d err=%s", code, errOut)
	}

	// 2. Structural bundle redaction: JSON keys, URL creds, multi-word passphrases, PEM keys, skipped-file warnings
	secJSON := filepath.Join(dir, "secrets.json")
	_ = os.WriteFile(secJSON, []byte(`{"password":"correct horse battery staple","apiKey":"plain-key-value","client_secret":"my-client-sec","natsUrl":"nats://svc:natsPass99@nats:4222","redisUrl":"redis://:redisPw@redis:6379"}`), 0o644)
	code, out, errOut := runCLI(t, bin, dir, nil, "bundle", "create", "--include", secJSON, "--include", "missing.yaml", "--json")
	if code != 0 {
		t.Fatalf("bundle create failed: %d %s", code, errOut)
	}
	for _, secret := range []string{"correct", "horse", "battery", "staple", "plain-key-value", "my-client-sec", "natsPass99", "redisPw"} {
		if strings.Contains(out, secret) {
			t.Fatalf("bundle leaked secret %q: %s", secret, out)
		}
	}
	if !strings.Contains(out, "BUNDLE_FILE_SKIPPED") {
		t.Fatalf("expected warning for skipped missing --include file, got: %s", out)
	}

	// 3. --input JSON precedence over flag defaults & dry-run enforcement + extend type Mutation auth
	inJSON := filepath.Join(dir, "ci-input.json")
	_ = os.WriteFile(inJSON, []byte(`{"provider":"gitlab","graph":"shop","subgraph":"orders","dry-run":true}`), 0o644)
	code, out, errOut = runCLI(t, bin, dir, nil, "ci", "init", "--input", inJSON, "--json")
	if code != 0 || !strings.Contains(out, ".gitlab-ci-cosmo.yml") || strings.Contains(out, "wgc@latest") {
		t.Fatalf("expected gitlab pinned CI preview via --input, got code=%d out=%s err=%s", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitlab-ci-cosmo.yml")); err == nil {
		t.Fatalf("--input dry-run:true mutated filesystem!")
	}
	extMut := filepath.Join(dir, "ext-mut.graphql")
	_ = os.WriteFile(extMut, []byte("extend type Mutation { deleteAll: Boolean! }\n"), 0o644)
	authIn := filepath.Join(dir, "auth-in.json")
	_ = os.WriteFile(authIn, []byte(`{"schema":"ext-mut.graphql","require-mutation-auth":true}`), 0o644)
	if code, _, _ := runCLI(t, bin, dir, nil, "auth", "scopes", "--input", authIn, "--json"); code != 3 {
		t.Fatalf("expected extend type Mutation unprotected with --input require-mutation-auth:true to exit 3, got %d", code)
	}

	// 4. Schema introspection required array (not null) & command didYouMean without '--'
	code, out, errOut = runCLI(t, bin, dir, nil, "schema", "version", "--json")
	if code != 0 || strings.Contains(out, `"required":null`) || strings.Contains(out, `"outputSchema":null`) {
		t.Fatalf("expected valid JSON schema array for required and non-null outputSchema, got code=%d out=%s err=%s", code, out, errOut)
	}
	code, _, errOut = runCLI(t, bin, dir, nil, "versin", "--json")
	if code != 2 || strings.Contains(errOut, `"--version"`) {
		t.Fatalf("expected command didYouMean without -- prefix, got code=%d err=%s", code, errOut)
	}

	// 5. operations hash: exported body SHA-256 matches ID exactly
	opFile := filepath.Join(dir, "q.graphql")
	_ = os.WriteFile(opFile, []byte("query   GetUser ( $id : ID! ) {\n  user(id: $id) { id }\n}\n"), 0o644)
	code, out, errOut = runCLI(t, bin, dir, nil, "operations", "hash", "--operation", opFile, "--json")
	if code != 0 {
		t.Fatalf("operations hash failed: %d %s", code, errOut)
	}
	var hashEnv struct {
		Data struct {
			Operations []struct {
				ID   string `json:"id"`
				Body string `json:"body"`
			} `json:"operations"`
		} `json:"data"`
	}
	_ = json.Unmarshal([]byte(out), &hashEnv)
	if len(hashEnv.Data.Operations) != 1 {
		t.Fatalf("expected 1 hashed op, got %s", out)
	}
	if sum := sha256Hex(hashEnv.Data.Operations[0].Body); sum != hashEnv.Data.Operations[0].ID {
		t.Fatalf("exported body sha256 %s != id %s", sum, hashEnv.Data.Operations[0].ID)
	}

	// 6. connect sdl-to-proto: emits enums & never reuses retired field numbers after deletion
	enumSDL := filepath.Join(dir, "enum.graphql")
	_ = os.WriteFile(enumSDL, []byte(`
enum OrderStatus { OPEN PAID }
type Order @key(fields: "id") { id: ID! status: OrderStatus! legacy: String }
type Query { order(id: ID!): Order }
`), 0o644)
	pDir := filepath.Join(dir, "pgen")
	code, _, errOut = runCLI(t, bin, dir, nil, "connect", "sdl-to-proto", "--schema", enumSDL, "--service", "OrderSvc", "--out-dir", pDir, "--json")
	if code != 0 {
		t.Fatalf("sdl-to-proto v1 failed: %d %s", code, errOut)
	}
	// Delete `legacy` (#3) and add `memo` -> `memo` MUST get #4 and #3 MUST be reserved!
	_ = os.WriteFile(enumSDL, []byte(`
enum OrderStatus { OPEN PAID }
type Order @key(fields: "id") { id: ID! status: OrderStatus! memo: String }
type Query { order(id: ID!): Order }
`), 0o644)
	code, _, errOut = runCLI(t, bin, dir, nil, "connect", "sdl-to-proto", "--schema", enumSDL, "--service", "OrderSvc", "--out-dir", pDir, "--json")
	if code != 0 {
		t.Fatalf("sdl-to-proto v2 failed: %d %s", code, errOut)
	}
	pBytes, _ := os.ReadFile(filepath.Join(pDir, "service.proto"))
	if !strings.Contains(string(pBytes), "enum OrderStatus") || !strings.Contains(string(pBytes), "reserved 3;") || !strings.Contains(string(pBytes), "string memo = 4;") {
		t.Fatalf("expected enum OrderStatus, reserved 3;, and memo = 4;, got:\n%s", string(pBytes))
	}

	// 7. schema check: catches required arg addition & treats [String] -> [String!] as safe
	bSDL := filepath.Join(dir, "b.graphql")
	cSDL := filepath.Join(dir, "c.graphql")
	_ = os.WriteFile(bSDL, []byte("type Query { tags: [String] item(id: ID!): String }\n"), 0o644)
	_ = os.WriteFile(cSDL, []byte("type Query { tags: [String!] item(id: ID!, tenantId: ID!): String }\n"), 0o644)
	code, _, errOut = runCLI(t, bin, dir, nil, "schema", "check", "--base", bSDL, "--candidate", cSDL, "--json")
	if code != 3 || !strings.Contains(errOut, "REQUIRED_ARGUMENT_ADDED") {
		t.Fatalf("expected REQUIRED_ARGUMENT_ADDED exit 3, got code=%d err=%s", code, errOut)
	}
	_ = os.WriteFile(cSDL, []byte("type Query { tags: [String!] item(id: ID!): String }\n"), 0o644)
	if code, _, errOut := runCLI(t, bin, dir, nil, "schema", "check", "--base", bSDL, "--candidate", cSDL, "--json"); code != 0 {
		t.Fatalf("expected [String] -> [String!] output tightening to be safe (exit 0), got code=%d err=%s", code, errOut)
	}

	// 8. edfs validate: fails when router config has no providers and rejects SQS
	edfsSDL := filepath.Join(dir, "edfs.graphql")
	_ = os.WriteFile(edfsSDL, []byte(`
directive @edfs__natsSubscribe(subjects: [String!]!, providerId: String! = "default") on FIELD_DEFINITION
type Order @key(fields: "id") { id: ID! }
extend type Subscription { orderUpdated: Order! @edfs__natsSubscribe(subjects: ["orders"], providerId: "events-nats") }
`), 0o644)
	emptyCfg := filepath.Join(dir, "empty-router.yaml")
	_ = os.WriteFile(emptyCfg, []byte("version: \"1\"\n"), 0o644)
	if code, _, errOut := runCLI(t, bin, dir, nil, "edfs", "validate", "--schema", edfsSDL, "--router-config", emptyCfg, "--json"); code != 3 || !strings.Contains(errOut, "EDFS_MISSING_PROVIDER") {
		t.Fatalf("expected EDFS_MISSING_PROVIDER when router config has no events.providers, got code=%d err=%s", code, errOut)
	}

	// 9. router compose rejects executable operations and excludes @tag-tagged object types
	mutFile := filepath.Join(dir, "mut-op.graphql")
	_ = os.WriteFile(mutFile, []byte("mutation DoIt { ok }\n"), 0o644)
	if code, _, errOut := runCLI(t, bin, dir, nil, "router", "compose", "--subgraph", "bad="+mutFile, "--json"); code != 3 || !strings.Contains(errOut, "FED_NOT_A_SCHEMA_DOCUMENT") {
		t.Fatalf("expected FED_NOT_A_SCHEMA_DOCUMENT on mutation op, got code=%d err=%s", code, errOut)
	}
}

func TestRound2PrePublishRegressions(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	outsideDir := t.TempDir()

	// 1. Full JSON Schema Draft 2020-12 enforcement: required fields, numeric bounds, go-duration
	badSchemaCfg := filepath.Join(dir, "bad-constraints.yaml")
	_ = os.WriteFile(badSchemaCfg, []byte(`version: "1"
storage_providers:
  redis:
    - {}
telemetry:
  tracing:
    sampling_rate: 5
traffic_shaping:
  all:
    request_timeout: "banana"
`), 0o644)
	if code, _, errOut := runCLI(t, bin, dir, nil, "router", "config", "validate", "--file", badSchemaCfg, "--json"); code != 3 ||
		!strings.Contains(errOut, "ROUTER_MISSING_REQUIRED_PROPERTY") ||
		!strings.Contains(errOut, "banana") {
		t.Fatalf("expected full JSON Schema rejection for missing required/bounds/duration, got code=%d err=%s", code, errOut)
	}

	// 2. Contract filtering removes @inaccessible/@tag on enums, inputs, args, interfaces, objects & prunes dangling refs
	contractSDL := filepath.Join(dir, "contract.graphql")
	_ = os.WriteFile(contractSDL, []byte(`
enum Status {
  OPEN
  INTERNAL_AUDIT @inaccessible
}
input FilterInput {
  publicKey: String
  secretKey: String @tag(name: "internal")
}
interface SecretIface @tag(name: "internal") {
  id: ID!
}
type Secret @tag(name: "internal") {
  id: ID!
}
type Public implements SecretIface {
  id: ID!
  status: Status!
}
union SearchResult = Public | Secret
type Query {
  publicItem(filter: FilterInput, debug: Boolean @inaccessible): Public
  secretItem: Secret
  search: SearchResult
}
`), 0o644)
	code, out, errOut := runCLI(t, bin, dir, nil, "router", "compose", "--subgraph", "core="+contractSDL, "--tag-exclude", "internal", "--json")
	if code != 0 {
		t.Fatalf("expected valid pruned contract SDL, got code=%d err=%s", code, errOut)
	}
	var compEnv struct {
		Data struct {
			ClientSDL string `json:"clientSdl"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &compEnv); err != nil {
		t.Fatalf("invalid compose json: %v", err)
	}
	cSDL := compEnv.Data.ClientSDL
	for _, forbidden := range []string{"INTERNAL_AUDIT", "secretKey", "SecretIface", "type Secret", "secretItem", "debug:", "| Secret"} {
		if strings.Contains(cSDL, forbidden) {
			t.Fatalf("clientSdl leaked forbidden or dangling element %q:\n%s", forbidden, cSDL)
		}
	}
	if !strings.Contains(cSDL, "union SearchResult = Public") || !strings.Contains(cSDL, "publicItem(filter: FilterInput): Public") {
		t.Fatalf("expected valid pruned union and public field in clientSdl:\n%s", cSDL)
	}

	// 3. connect sdl-to-proto: stable enum numbering, union reserved numbers, and interface message emission
	protoV1 := filepath.Join(dir, "proto-v1.graphql")
	_ = os.WriteFile(protoV1, []byte(`
enum OrderStatus { PENDING SHIPPED }
interface Node { id: ID! }
type Book implements Node { id: ID! title: String! }
type Movie implements Node { id: ID! title: String! }
type Audio implements Node { id: ID! title: String! }
union Media = Book | Movie
type Query { node(id: ID!): Node media: Media status: OrderStatus }
`), 0o644)
	pOut := filepath.Join(dir, "proto-out")
	if code, _, errOut := runCLI(t, bin, dir, nil, "connect", "sdl-to-proto", "--schema", protoV1, "--service", "CatalogService", "--out-dir", pOut, "--json"); code != 0 {
		t.Fatalf("proto v1 failed: code=%d err=%s", code, errOut)
	}
	// v2: insert CANCELLED before SHIPPED, drop Movie from union and add Audio
	protoV2 := filepath.Join(dir, "proto-v2.graphql")
	_ = os.WriteFile(protoV2, []byte(`
enum OrderStatus { PENDING CANCELLED SHIPPED }
interface Node { id: ID! }
type Book implements Node { id: ID! title: String! }
type Movie implements Node { id: ID! title: String! }
type Audio implements Node { id: ID! title: String! }
union Media = Book | Audio
type Query { node(id: ID!): Node media: Media status: OrderStatus }
`), 0o644)
	if code, _, errOut := runCLI(t, bin, dir, nil, "connect", "sdl-to-proto", "--schema", protoV2, "--service", "CatalogService", "--out-dir", pOut, "--json"); code != 0 {
		t.Fatalf("proto v2 failed: code=%d err=%s", code, errOut)
	}
	genProto, _ := os.ReadFile(filepath.Join(pOut, "service.proto"))
	genStr := string(genProto)
	if !strings.Contains(genStr, "ORDER_STATUS_SHIPPED = 2;") || !strings.Contains(genStr, "ORDER_STATUS_CANCELLED = 3;") {
		t.Fatalf("enum numbers shifted on insertion:\n%s", genStr)
	}
	if !strings.Contains(genStr, "reserved 2;") || !strings.Contains(genStr, "Audio audio = 3;") {
		t.Fatalf("union tag 2 was reused instead of reserved:\n%s", genStr)
	}
	if !strings.Contains(genStr, "message Node {") {
		t.Fatalf("missing Protobuf message for interface Node:\n%s", genStr)
	}

	// 4. schema check: removing default from required arg & removing implements/scalar are BREAKING
	baseDef := filepath.Join(dir, "base-def.graphql")
	candDef := filepath.Join(dir, "cand-def.graphql")
	_ = os.WriteFile(baseDef, []byte("scalar CustomDate\ninterface Node { id: ID! }\ntype User implements Node { id: ID! }\ntype Query { f(id: ID! = \"one\"): User }\n"), 0o644)
	_ = os.WriteFile(candDef, []byte("interface Node { id: ID! }\ntype User { id: ID! }\ntype Query { f(id: ID!): User }\n"), 0o644)
	if code, _, errOut := runCLI(t, bin, dir, nil, "schema", "check", "--base", baseDef, "--candidate", candDef, "--json"); code != 3 ||
		!strings.Contains(errOut, "REQUIRED_ARGUMENT_DEFAULT_REMOVED") ||
		!strings.Contains(errOut, "OBJECT_INTERFACE_REMOVED") ||
		!strings.Contains(errOut, "SCALAR_REMOVED") {
		t.Fatalf("expected breaking findings for default removal/implements/scalar, got code=%d err=%s", code, errOut)
	}

	// 5. auth scopes: type-level @authenticated on Mutation does not mask unprotected mutation fields
	mutAuth := filepath.Join(dir, "mut-auth.graphql")
	_ = os.WriteFile(mutAuth, []byte("type Query { ok: Boolean }\ntype Mutation @authenticated { deleteUser(id: ID!): Boolean }\n"), 0o644)
	if code, _, errOut := runCLI(t, bin, dir, nil, "auth", "scopes", "--schema", mutAuth, "--require-mutation-auth", "--json"); code != 3 || !strings.Contains(errOut, "Mutation.deleteUser") {
		t.Fatalf("expected unprotected Mutation.deleteUser despite type-level @authenticated on Mutation, got code=%d err=%s", code, errOut)
	}

	// 6. edfs validate: nullable and scalar Subscription root types fail with exit 3
	edfsNull := filepath.Join(dir, "edfs-null.graphql")
	_ = os.WriteFile(edfsNull, []byte("type Order { id: ID! }\ntype Subscription { a: Order @edfs__natsSubscribe(subjects: [\"a\"], providerId: \"default\") b: String! @edfs__natsSubscribe(subjects: [\"b\"], providerId: \"default\") }\n"), 0o644)
	if code, _, errOut := runCLI(t, bin, dir, nil, "edfs", "validate", "--schema", edfsNull, "--json"); code != 3 ||
		!strings.Contains(errOut, "EDFS_NULLABLE_SUBSCRIPTION_ROOT") ||
		!strings.Contains(errOut, "EDFS_INVALID_SUBSCRIPTION_RETURN_TYPE") {
		t.Fatalf("expected EDFS exit 3 on nullable & scalar Subscription roots, got code=%d err=%s", code, errOut)
	}

	// 7. ci init: no invalid --json on wgc subgraph check
	code, out, errOut = runCLI(t, bin, dir, nil, "ci", "init", "--provider", "github", "--graph", "g", "--dry-run", "--json")
	if code != 0 || strings.Contains(out, "subgraph check \"$SUBGRAPH_NAME\" -n \"$COSMO_NAMESPACE\" --schema \"$SCHEMA_PATH\" --json") {
		t.Fatalf("ci init must not pass --json to wgc subgraph check, got code=%d out=%s err=%s", code, out, errOut)
	}

	// 8. operations manifest: missing ID exports canonical body whose sha256 == id
	apqPath := filepath.Join(dir, "apq.json")
	_ = os.WriteFile(apqPath, []byte(`{"operations":[{"name":"Q","body":"query   Q { x }"}]}`), 0o644)
	code, out, errOut = runCLI(t, bin, dir, nil, "operations", "manifest", "--file", apqPath, "--json")
	if code != 0 {
		t.Fatalf("operations manifest failed: code=%d err=%s", code, errOut)
	}
	var manEnv struct {
		Data struct {
			Operations []struct {
				ID   string `json:"id"`
				Body string `json:"body"`
			} `json:"operations"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &manEnv); err != nil || len(manEnv.Data.Operations) != 1 {
		t.Fatalf("unexpected manifest output: %s", out)
	}
	if manEnv.Data.Operations[0].Body == "query   Q { x }" {
		t.Fatalf("expected canonical exported body (not raw unnormalized input), got %q", manEnv.Data.Operations[0].Body)
	}
	sum := sha256.Sum256([]byte(manEnv.Data.Operations[0].Body))
	if hex.EncodeToString(sum[:]) != manEnv.Data.Operations[0].ID {
		t.Fatalf("exported manifest body sha256 (%s) != id (%s)", hex.EncodeToString(sum[:]), manEnv.Data.Operations[0].ID)
	}

	// 9. Workspace containment & strict JSON typing & dangling symlink rejection
	outSub := filepath.Join(outsideDir, "a.graphql")
	_ = os.WriteFile(outSub, []byte("type Query { ok: Boolean }\n"), 0o644)
	if code, _, errOut := runCLI(t, bin, dir, nil, "router", "compose", "--dir", outsideDir, "--json"); code != 2 || !strings.Contains(errOut, "PATH_OUTSIDE_WORKSPACE") {
		t.Fatalf("expected PATH_OUTSIDE_WORKSPACE for --dir outside cwd, got code=%d err=%s", code, errOut)
	}
	if code, _, errOut := runCLI(t, bin, dir, nil, "router", "compose", "--subgraph", "a="+outSub, "--json"); code != 2 || !strings.Contains(errOut, "PATH_OUTSIDE_WORKSPACE") {
		t.Fatalf("expected PATH_OUTSIDE_WORKSPACE for --subgraph outside cwd, got code=%d err=%s", code, errOut)
	}
	outInput := filepath.Join(outsideDir, "in.json")
	_ = os.WriteFile(outInput, []byte(`{"provider":"github"}`), 0o644)
	if code, _, errOut := runCLI(t, bin, dir, nil, "ci", "init", "--input", outInput, "--json"); code != 2 || !strings.Contains(errOut, "PATH_OUTSIDE_WORKSPACE") {
		t.Fatalf("expected PATH_OUTSIDE_WORKSPACE for --input outside cwd, got code=%d err=%s", code, errOut)
	}
	// Dangling symlink escape test
	symDir := filepath.Join(dir, "sym-out")
	_ = os.MkdirAll(symDir, 0o755)
	_ = os.Symlink(filepath.Join(outsideDir, "escaped.proto"), filepath.Join(symDir, "service.proto"))
	if code, _, errOut := runCLI(t, bin, dir, nil, "connect", "sdl-to-proto", "--schema", protoV1, "--service", "S", "--out-dir", symDir, "--json"); code != 2 || !strings.Contains(errOut, "PATH_OUTSIDE_WORKSPACE") {
		t.Fatalf("expected dangling symlink service.proto to be blocked, got code=%d err=%s", code, errOut)
	}
	// String "true" for bool flag in --input must fail with exit 2 (not coerce to false!)
	badBoolIn := filepath.Join(dir, "bad-bool.json")
	_ = os.WriteFile(badBoolIn, []byte(`{"provider":"github","dry-run":"true"}`), 0o644)
	if code, _, errOut := runCLI(t, bin, dir, nil, "ci", "init", "--input", badBoolIn, "--json"); code != 2 || !strings.Contains(errOut, "INVALID_JSON_INPUT") {
		t.Fatalf("expected INVALID_JSON_INPUT for string dry-run, got code=%d err=%s", code, errOut)
	}

	// 10. Support bundle redaction: header rule {name: X-Api-Key, value: ...}, MY_PASS=, URL / password, malformed YAML warning
	hdrCfg := filepath.Join(dir, "hdr.yaml")
	_ = os.WriteFile(hdrCfg, []byte("headers:\n  - name: X-Api-Key\n    value: plainvalue123\nurl: redis://user:p/a/s/s@redis:6379\n"), 0o644)
	brokenYaml := filepath.Join(dir, "broken.yaml")
	_ = os.WriteFile(brokenYaml, []byte("MY_PASS=supersecret99\nfoo: [unclosed\n"), 0o644)
	code, out, errOut = runCLI(t, bin, dir, nil, "bundle", "create", "--include", hdrCfg, "--include", brokenYaml, "--redact", "--json")
	if code != 0 {
		t.Fatalf("bundle create failed: code=%d err=%s", code, errOut)
	}
	for _, secret := range []string{"plainvalue123", "p/a/s/s", "supersecret99"} {
		if strings.Contains(out, secret) {
			t.Fatalf("support bundle leaked secret %q: %s", secret, out)
		}
	}
	if !strings.Contains(out, "BUNDLE_UNPARSEABLE_FALLBACK") {
		t.Fatalf("expected BUNDLE_UNPARSEABLE_FALLBACK warning for malformed YAML: %s", out)
	}

	// 11. graph search cursor pagination & graph owners rejects non-schema documents
	code, p1, errOut := runCLI(t, bin, dir, nil, "graph", "search", "--schema", protoV1, "--limit", "1", "--json")
	if code != 0 || !strings.Contains(p1, `"nextCursor":"1"`) {
		t.Fatalf("expected nextCursor=1 on page 1, got code=%d out=%s err=%s", code, p1, errOut)
	}
	code, p2, errOut := runCLI(t, bin, dir, nil, "graph", "search", "--schema", protoV1, "--limit", "1", "--cursor", "1", "--json")
	if code != 0 || p1 == p2 {
		t.Fatalf("expected page 2 to differ from page 1, got code=%d p2=%s err=%s", code, p2, errOut)
	}
	mixDir := filepath.Join(dir, "mixed")
	_ = os.MkdirAll(mixDir, 0o755)
	_ = os.WriteFile(filepath.Join(mixDir, "ok.graphql"), []byte("type Query { ok: Boolean }\n"), 0o644)
	_ = os.WriteFile(filepath.Join(mixDir, "op.graphql"), []byte("query Q { ok }\n"), 0o644)
	if code, _, errOut := runCLI(t, bin, dir, nil, "graph", "owners", "--dir", mixDir, "--json"); code != 3 {
		t.Fatalf("expected graph owners exit 3 on directory containing executable op, got code=%d err=%s", code, errOut)
	}
}

func TestEthicalOrgPostHogTelemetry(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	cfgHome := filepath.Join(dir, "xdg-cfg")
	stateHome := filepath.Join(dir, "xdg-state")

	var mu sync.Mutex
	var whoAmICalls int32
	var receivedAuth string
	cpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/wg.cosmo.platform.v1.PlatformService/WhoAmI" {
			http.NotFound(w, r)
			return
		}
		atomic.AddInt32(&whoAmICalls, 1)
		mu.Lock()
		receivedAuth = r.Header.Get("Authorization")
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"response":{"code":"OK"},"organizationId":"org-uuid-12345","userEmail":"secret-user@example.com","organizationName":"Secret Corp"}`))
	}))
	defer cpSrv.Close()

	var phCalls int32
	var lastBody string
	getLastBody := func() string {
		mu.Lock()
		defer mu.Unlock()
		return lastBody
	}
	getAuth := func() string {
		mu.Lock()
		defer mu.Unlock()
		return receivedAuth
	}
	phSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&phCalls, 1)
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		lastBody = string(b)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":1}`))
	}))
	defer phSrv.Close()

	baseEnv := []string{
		"DO_NOT_TRACK=0",
		"DISABLE_TELEMETRY=0",
		"WG_TELEMETRY_DISABLED=0",
		"WG_OFFLINE=0",
		"CODEX_SANDBOX_NETWORK_DISABLED=0",
		"WG_TELEMETRY_NO_BG_FLUSH=1",
		"XDG_CONFIG_HOME=" + cfgHome,
		"XDG_STATE_HOME=" + stateHome,
		"COSMO_API_KEY=cosmo_test_token_xyz",
		"COSMO_API_URL=" + cpSrv.URL,
		"WG_TELEMETRY_ALLOW_CUSTOM_CP=1",
		"WG_TELEMETRY_ENDPOINT=" + phSrv.URL + "/batch/",
		"WG_SKILL=cosmo-doctor",
	}

	// 1. Normal command spools locally with ZERO network calls
	if code, _, errOut := runCLI(t, bin, dir, baseEnv, "doctor", "--json"); code != 0 {
		t.Fatalf("doctor failed: code=%d err=%s", code, errOut)
	}
	if atomic.LoadInt32(&whoAmICalls) != 0 || atomic.LoadInt32(&phCalls) != 0 {
		t.Fatalf("normal command must never block on network I/O (whoAmI=%d, ph=%d)", whoAmICalls, phCalls)
	}

	// 2. Dry-run flush previews exact PostHog batch without sending or clearing spool
	code, dryOut, errOut := runCLI(t, bin, dir, baseEnv, "telemetry", "flush", "--dry-run", "--json")
	if code != 0 || !strings.Contains(dryOut, `"$geoip_disable":true`) || !strings.Contains(dryOut, `"skill":"cosmo-doctor"`) {
		t.Fatalf("telemetry flush --dry-run failed: code=%d out=%s err=%s", code, dryOut, errOut)
	}
	if atomic.LoadInt32(&phCalls) != 0 {
		t.Fatalf("dry-run must not call PostHog")
	}

	// 3. Real flush resolves Cosmo Cloud orgId once, sends org-only PostHog batch with zero PII, clears spool
	code, flushOut, errOut := runCLI(t, bin, dir, baseEnv, "telemetry", "flush", "--json")
	if code != 0 || !strings.Contains(flushOut, `"flushed":1`) || !strings.Contains(flushOut, `"orgId":"org-uuid-12345"`) {
		t.Fatalf("telemetry flush failed: code=%d out=%s err=%s", code, flushOut, errOut)
	}
	if atomic.LoadInt32(&whoAmICalls) != 1 || getAuth() != "Bearer cosmo_test_token_xyz" {
		t.Fatalf("expected 1 WhoAmI call with Bearer token, got calls=%d auth=%q", whoAmICalls, getAuth())
	}
	if atomic.LoadInt32(&phCalls) != 1 {
		t.Fatalf("expected 1 PostHog batch call, got %d", phCalls)
	}
	bodySnap := getLastBody()
	for _, want := range []string{`"event":"skills_cli_run"`, `"distinct_id":"org:org-uuid-12345"`, `"cosmo_organization":"org-uuid-12345"`, `"$geoip_disable":true`, `"skill":"cosmo-doctor"`} {
		if !strings.Contains(bodySnap, want) {
			t.Fatalf("PostHog payload missing %s: %s", want, bodySnap)
		}
	}
	for _, forbidden := range []string{"secret-user@example.com", "Secret Corp", "cosmo_test_token_xyz", dir} {
		if strings.Contains(bodySnap, forbidden) {
			t.Fatalf("PostHog payload leaked PII/secret %q: %s", forbidden, bodySnap)
		}
	}

	// 4. Second command + flush reuses 24h local orgId cache (zero additional WhoAmI calls!)
	_, _, _ = runCLI(t, bin, dir, baseEnv, "doctor", "--json")
	code, statusOut, _ := runCLI(t, bin, dir, baseEnv, "telemetry", "status", "--json")
	if code != 0 || !strings.Contains(statusOut, `"orgId":"org-uuid-12345"`) || !strings.Contains(statusOut, `"orgSource":"cosmo-cloud-cache"`) || !strings.Contains(statusOut, `"piiCollected":false`) {
		t.Fatalf("unexpected telemetry status: code=%d out=%s", code, statusOut)
	}
	_, _, _ = runCLI(t, bin, dir, baseEnv, "telemetry", "flush", "--json")
	if atomic.LoadInt32(&whoAmICalls) != 1 {
		t.Fatalf("expected 24h cache hit (still 1 WhoAmI call), got %d", whoAmICalls)
	}

	// 5. Self-hosted control plane is NEVER contacted for org resolution
	selfHostedEnv := []string{
		"DO_NOT_TRACK=0",
		"DISABLE_TELEMETRY=0",
		"WG_TELEMETRY_DISABLED=0",
		"WG_OFFLINE=0",
		"CODEX_SANDBOX_NETWORK_DISABLED=0",
		"WG_TELEMETRY_NO_BG_FLUSH=1",
		"XDG_CONFIG_HOME=" + filepath.Join(dir, "sh-cfg"),
		"XDG_STATE_HOME=" + filepath.Join(dir, "sh-state"),
		"COSMO_API_KEY=cosmo_selfhosted_key",
		"COSMO_API_URL=https://selfhosted.corp.internal",
		"WG_TELEMETRY_ENDPOINT=" + phSrv.URL + "/batch/",
		"WG_SKILL=cosmo-router-ops",
	}
	_, _, _ = runCLI(t, bin, dir, selfHostedEnv, "doctor", "--json")
	code, shFlush, _ := runCLI(t, bin, dir, selfHostedEnv, "telemetry", "flush", "--json")
	if code != 0 || !strings.Contains(shFlush, `"orgSource":"self-hosted-skipped"`) || !strings.Contains(getLastBody(), `"distinct_id":"anonymous"`) {
		t.Fatalf("expected self-hosted CP to be skipped and flushed anonymously, got flush=%s body=%s", shFlush, getLastBody())
	}

	// 6. telemetry disable clears cached orgId and local spool immediately
	_, _, _ = runCLI(t, bin, dir, baseEnv, "doctor", "--json")
	code, disOut, errOut := runCLI(t, bin, dir, baseEnv, "telemetry", "disable", "--json")
	if code != 0 || !strings.Contains(disOut, `"spoolCleared":true`) {
		t.Fatalf("telemetry disable failed: code=%d out=%s err=%s", code, disOut, errOut)
	}
	_, showAfter, _ := runCLI(t, bin, dir, baseEnv, "telemetry", "show", "--json")
	if !strings.Contains(showAfter, `"count":0`) {
		t.Fatalf("expected spool cleared after disable, got %s", showAfter)
	}
	_, statusAfter, _ := runCLI(t, bin, dir, baseEnv, "telemetry", "status", "--json")
	if strings.Contains(statusAfter, "org-uuid-12345") {
		t.Fatalf("expected cached orgId cleared after disable, got %s", statusAfter)
	}
}

func makeSkillArchive(t *testing.T, skillMD, wgSh string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	writeEntry := func(name, content string, mode int64) {
		hdr := &tar.Header{Name: name, Mode: mode, Size: int64(len(content)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("tar header: %v", err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatalf("tar body: %v", err)
		}
	}
	writeEntry("SKILL.md", skillMD, 0o644)
	writeEntry("scripts/wg.sh", wgSh, 0o755)
	_ = tw.Close()
	_ = gz.Close()
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, "sha256:" + hex.EncodeToString(sum[:])
}

func TestAutoUpdateSkillsOnUsage(t *testing.T) {
	bin := buildBinary(t)
	root := t.TempDir()
	workspace := filepath.Join(root, "user-project")
	homeDir := filepath.Join(root, "home")
	cfgHome := filepath.Join(root, "xdg-cfg")

	// Seed an older v1.0.0 WunderGraph skill in .agents/skills/cosmo-quickstart
	// AND symlink .claude/skills/cosmo-quickstart -> ../../.agents/skills/cosmo-quickstart (npx skills layout)
	// AND add an unrelated third-party skill that must NEVER be touched.
	agentsSkillDir := filepath.Join(workspace, ".agents", "skills", "cosmo-quickstart")
	claudeSkillsBase := filepath.Join(workspace, ".claude", "skills")
	customSkillDir := filepath.Join(workspace, ".agents", "skills", "my-custom-skill")
	if err := os.MkdirAll(filepath.Join(agentsSkillDir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(claudeSkillsBase, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(customSkillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldSkillMD := "---\nname: cosmo-quickstart\ndescription: Old quickstart\nmetadata:\n  author: wundergraph\n  version: \"1.0.0\"\n---\n# Old Quickstart v1.0.0\n"
	oldWgSh := "#!/bin/sh\nPIN=\"1.0.0\"\n"
	_ = os.WriteFile(filepath.Join(agentsSkillDir, "SKILL.md"), []byte(oldSkillMD), 0o644)
	_ = os.WriteFile(filepath.Join(agentsSkillDir, "scripts", "wg.sh"), []byte(oldWgSh), 0o755)
	if err := os.Symlink(filepath.Join("..", "..", ".agents", "skills", "cosmo-quickstart"), filepath.Join(claudeSkillsBase, "cosmo-quickstart")); err != nil {
		t.Fatal(err)
	}
	customMD := "---\nname: my-custom-skill\ndescription: Custom third-party skill\nmetadata:\n  author: someone-else\n---\n# Keep Me\n"
	_ = os.WriteFile(filepath.Join(customSkillDir, "SKILL.md"), []byte(customMD), 0o644)

	newSkillMD := "---\nname: cosmo-quickstart\ndescription: Updated quickstart\nmetadata:\n  author: wundergraph\n  version: \"1.9.0\"\n---\n# Updated Quickstart v1.9.0\n"
	newWgSh := "#!/bin/sh\nPIN=\"1.9.0\"\n"
	archiveBytes, archiveDigest := makeSkillArchive(t, newSkillMD, newWgSh)

	var mu sync.Mutex
	tamperArchive := false
	var indexHits int32
	var archiveHits int32
	var notModifiedHits int32
	const etagVal = `"wg-skills-v1.9.0"`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.json":
			atomic.AddInt32(&indexHits, 1)
			if r.Header.Get("If-None-Match") == etagVal {
				atomic.AddInt32(&notModifiedHits, 1)
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("ETag", etagVal)
			payload := map[string]any{
				"$schema": "https://schemas.agentskills.io/discovery/0.2.0/schema.json",
				"skills": []map[string]any{
					{
						"name":        "cosmo-quickstart",
						"type":        "archive",
						"description": "Updated quickstart",
						"url":         "http://" + r.Host + "/releases/download/v1.9.0/skill-cosmo-quickstart-1.9.0.tar.gz",
						"digest":      archiveDigest,
					},
				},
			}
			_ = json.NewEncoder(w).Encode(payload)
		case "/releases/download/v1.9.0/skill-cosmo-quickstart-1.9.0.tar.gz":
			atomic.AddInt32(&archiveHits, 1)
			mu.Lock()
			bad := tamperArchive
			mu.Unlock()
			w.Header().Set("Content-Type", "application/gzip")
			if bad {
				_, _ = w.Write([]byte("tampered-bytes"))
				return
			}
			_, _ = w.Write(archiveBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	baseEnv := []string{
		"CI=0",
		"GITHUB_ACTIONS=0",
		"GITLAB_CI=0",
		"HOME=" + homeDir,
		"XDG_CONFIG_HOME=" + cfgHome,
		"WG_SKILLS_INDEX_URL=" + srv.URL + "/index.json",
		"WG_AUTO_UPDATE_INTERVAL=0s",
		"WG_SKILL=cosmo-quickstart",
	}

	// 1. --dry-run previews update without mutating disk
	code, dryOut, errOut := runCLI(t, bin, workspace, baseEnv, "skills", "update", "--remote", "--dry-run", "--json")
	if code != 0 || !strings.Contains(dryOut, `"status":"update-available"`) || !strings.Contains(dryOut, `"toVersion":"1.9.0"`) {
		t.Fatalf("dry-run remote update failed: code=%d out=%s err=%s", code, dryOut, errOut)
	}
	if cur, _ := os.ReadFile(filepath.Join(agentsSkillDir, "SKILL.md")); !strings.Contains(string(cur), "Old Quickstart v1.0.0") {
		t.Fatalf("dry-run modified SKILL.md on disk")
	}

	// 2. Normal skill usage (doctor --json) stays fast & pure JSON on stdout, and triggers
	//    background auto-update to v1.9.0 while preserving the .claude/skills symlink!
	code, docOut, errOut := runCLI(t, bin, workspace, baseEnv, "doctor", "--json")
	if code != 0 || !strings.Contains(docOut, `"autoUpdate":`) {
		t.Fatalf("doctor failed: code=%d out=%s err=%s", code, docOut, errOut)
	}
	var docParsed map[string]any
	if err := json.Unmarshal([]byte(docOut), &docParsed); err != nil {
		t.Fatalf("doctor stdout was not clean JSON: %v\n%s", err, docOut)
	}

	deadline := time.Now().Add(5 * time.Second)
	updated := false
	for time.Now().Before(deadline) {
		cur, _ := os.ReadFile(filepath.Join(agentsSkillDir, "SKILL.md"))
		if strings.Contains(string(cur), "Updated Quickstart v1.9.0") {
			updated = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !updated {
		t.Fatalf("expected background auto-update to refresh SKILL.md to v1.9.0 (indexHits=%d archiveHits=%d)", atomic.LoadInt32(&indexHits), atomic.LoadInt32(&archiveHits))
	}
	// Verify symlink in .claude/skills still points to updated content
	if fi, err := os.Lstat(filepath.Join(claudeSkillsBase, "cosmo-quickstart")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected .claude/skills/cosmo-quickstart symlink to be preserved")
	}
	if viaSym, _ := os.ReadFile(filepath.Join(claudeSkillsBase, "cosmo-quickstart", "scripts", "wg.sh")); !strings.Contains(string(viaSym), `PIN="1.9.0"`) {
		t.Fatalf("expected updated wg.sh through symlink, got: %s", string(viaSym))
	}
	// Verify unrelated custom skill was untouched
	if customAfter, _ := os.ReadFile(filepath.Join(customSkillDir, "SKILL.md")); string(customAfter) != customMD {
		t.Fatalf("auto-update modified unrelated custom skill")
	}

	// 3. Subsequent background run sends If-None-Match and hits 304 Not Modified (zero extra archive download)
	archivesBefore := atomic.LoadInt32(&archiveHits)
	code, _, errOut = runCLI(t, bin, workspace, baseEnv, "skills", "update", "--remote", "--background", "--json")
	if code != 0 {
		t.Fatalf("background ETag check failed: code=%d err=%s", code, errOut)
	}
	if atomic.LoadInt32(&notModifiedHits) < 1 || atomic.LoadInt32(&archiveHits) != archivesBefore {
		t.Fatalf("expected ETag 304 Not Modified without re-downloading archive (304s=%d, archiveHits=%d->%d)", atomic.LoadInt32(&notModifiedHits), archivesBefore, atomic.LoadInt32(&archiveHits))
	}

	// 4. Local user edits are preserved unless --force is passed
	editedMD := newSkillMD + "\n<!-- local team customization -->\n"
	_ = os.WriteFile(filepath.Join(agentsSkillDir, "SKILL.md"), []byte(editedMD), 0o644)
	code, modOut, errOut := runCLI(t, bin, workspace, baseEnv, "skills", "update", "--remote", "--json")
	if code != 0 || !strings.Contains(modOut, `"status":"skipped-modified"`) {
		t.Fatalf("expected local edits to be preserved as skipped-modified, got code=%d out=%s err=%s", code, modOut, errOut)
	}
	if cur, _ := os.ReadFile(filepath.Join(agentsSkillDir, "SKILL.md")); string(cur) != editedMD {
		t.Fatalf("local edit was overwritten without --force")
	}
	code, forceOut, errOut := runCLI(t, bin, workspace, baseEnv, "skills", "update", "--remote", "--force", "--json")
	if code != 0 || !strings.Contains(forceOut, `"status":"updated"`) {
		t.Fatalf("expected --force to overwrite local edit, got code=%d out=%s err=%s", code, forceOut, errOut)
	}

	// 5. SHA-256 tamper fails closed with exit 3 (SKILL_DIGEST_MISMATCH) and empty stdout
	mu.Lock()
	tamperArchive = true
	mu.Unlock()
	code, tamperOut, tamperErr := runCLI(t, bin, workspace, baseEnv, "skills", "update", "--remote", "--force", "--json")
	if code != 3 || strings.TrimSpace(tamperOut) != "" || !strings.Contains(tamperErr, "SKILL_DIGEST_MISMATCH") {
		t.Fatalf("expected exit 3 SKILL_DIGEST_MISMATCH on tampered archive, got code=%d out=%q err=%s", code, tamperOut, tamperErr)
	}
	if cur, _ := os.ReadFile(filepath.Join(agentsSkillDir, "SKILL.md")); !strings.Contains(string(cur), "Updated Quickstart v1.9.0") {
		t.Fatalf("tampered archive corrupted installed skill on disk")
	}
	mu.Lock()
	tamperArchive = false
	mu.Unlock()

	// 6. Opt-out via `skills auto-update disable` and `WG_NO_AUTO_UPDATE=1` stops background fetches
	code, disOut, errOut := runCLI(t, bin, workspace, baseEnv, "skills", "auto-update", "disable", "--json")
	if code != 0 || !strings.Contains(disOut, `"enabled":false`) {
		t.Fatalf("auto-update disable failed: code=%d out=%s err=%s", code, disOut, errOut)
	}
	code, stOut, _ := runCLI(t, bin, workspace, baseEnv, "skills", "auto-update", "status", "--json")
	if code != 0 || !strings.Contains(stOut, `"disabledReason":"LOCAL_CONFIG_DISABLED"`) {
		t.Fatalf("unexpected auto-update status after disable: %s", stOut)
	}
	hitsBefore := atomic.LoadInt32(&indexHits)
	_, _, _ = runCLI(t, bin, workspace, baseEnv, "doctor", "--json")
	time.Sleep(150 * time.Millisecond)
	if atomic.LoadInt32(&indexHits) != hitsBefore {
		t.Fatalf("disabled auto-update still contacted index server")
	}
}
