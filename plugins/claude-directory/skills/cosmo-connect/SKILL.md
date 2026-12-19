---
name: cosmo-connect
description: >-
  Wrap non-GraphQL backends (REST/OpenAPI, SOAP/WSDL, gRPC, databases) as
  federated subgraphs with Cosmo Connect, design consumer-friendly GraphQL
  schemas over specs, choose between sidecar plugins and standalone gRPC
  services, generate Protobuf v3 with proto.lock, and validate routing URLs. Use
  when federating REST or gRPC services into Cosmo. Do not use for native
  GraphQL subgraphs (use graphql-schema-and-federation).
license: Apache-2.0
compatibility: >-
  Works 100% offline with wg-skills >= 1.0.0 for OpenAPI-to-SDL, SDL-to-Proto,
  routing-URL checks, and local composition.
metadata:
  author: wundergraph
  version: "1.0.0"
  min-cli-version: "1.0.0"
---

# Cosmo Connect: Federate REST, OpenAPI & gRPC Backends

Turn OpenAPI/REST and gRPC services into typed, federated Cosmo subgraphs without writing boilerplate GraphQL servers.

## Step 0: Preflight Check

- Run wg-skills `version`.

> **Using wg-skills:** The wg-skills checks named in this skill belong to WunderGraph's optional, separately obtained command-line tool (1.0.0 or later). Use it only if it is already available and the user agrees: before the first check in a conversation, say that it is a local WunderGraph tool and what it will check, and ask. Do not obtain or update it yourself. Run each check with the inputs listed, ask for JSON output, and set the environment variable WG_OFFLINE to 1 on every run so that the tool sends and downloads nothing. Use its built-in command reference only to look up syntax. If it is not available or the user declines, continue with the guidance here and tell the user which checks did not run.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.

## Decision Tree: Sidecar Plugin vs. Standalone gRPC Service

| Choose... | When... | Routing URL Pattern |
| :--- | :--- | :--- |
| **Sidecar Router Plugin** | Lightweight adapter co-located with Cosmo Router, low operational overhead, simple REST/data wrapping. | Managed locally by router plugin lifecycle |
| **Standalone gRPC Service** | Independent scaling, strict team ownership, existing gRPC microservice, or non-Go runtime. | **`dns:///service.namespace.svc:50051`** (never `http://`) |

## Workflow

1. **Generate a consumer-friendly GraphQL SDL skeleton from OpenAPI (preview first):**
   - Run wg-skills `connect openapi-to-sdl` (file `./openapi.yaml`, out-sdl `./subgraphs/payments.graphql`, dry-run).
   Refine the generated SDL for GraphQL consumers (clean camelCase fields, proper `@key(fields: "id")` entities, nullable error-tolerant fields) instead of blindly mirroring raw REST paths.
2. **Validate Cosmo Connect gRPC compatibility and routing URL:**
   - Run wg-skills `connect check` (schema `./subgraphs/payments.graphql`, routing-url `dns:///payments:50051`, mode `standalone-grpc`).
   - Exit `3` (`CONNECT_VALIDATION_FAILED`): fix `CONNECT_GRPC_ROUTING_URL_SCHEME` (`http://` -> `dns:///`) or remove unsupported `Subscription` root fields (`CONNECT_GRPC_SUBSCRIPTION_UNSUPPORTED`).
3. **Compile SDL to deterministic Protobuf v3 + `proto.lock`:**
   - Run wg-skills `connect sdl-to-proto` (schema `./subgraphs/payments.graphql`, service `PaymentsService`, go-package `payments/v1`, out-dir `./proto`).
   Always commit `proto.lock` (including `reservedNumbers`) so offline preview regenerations preserve Protobuf field/enum/union numbers and never reuse retired wire tags. Note that wg-skills `connect sdl-to-proto` is an offline pre-check generator with its own lock format; for production Cosmo Router gRPC deployment (`protographic` lock, `mapping.json`, and Go plugin scaffolding), run wgc `grpc-service generate` directly against the SDL.
4. **Closed-loop verification gate:**
   - Run wg-skills `router compose` (dir `./subgraphs`).
   Confirm both `connect check` and `router compose` exit `0`.

## High-Impact Pitfalls

- **Using `http://` instead of `dns:///` for gRPC routing URLs:** Standalone gRPC Connect subgraphs require gRPC resolver syntax (`dns:///host:port` or `static:///host:port`). HTTP URLs fail routing validation.
- **GraphQL Subscriptions over gRPC Connect:** Subscriptions are not supported directly over standard gRPC Connect subgraphs; hand off real-time event streams to `cosmo-streams` (EDFS).
- **Skipping `proto.lock`:** Regenerating `.proto` without locking field numbers silently breaks wire compatibility for running routers.

## References (Load Conditionally, 1 Hop Only)

- Read [references/sidecar-vs-service-and-grpc.md](references/sidecar-vs-service-and-grpc.md) ONLY when deciding plugin architecture, evolving `proto.lock`, or testing plugins without containers.
