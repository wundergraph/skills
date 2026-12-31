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
metadata:
  author: wundergraph
  version: "1.0.0"
---

# Cosmo Connect: Federate REST, OpenAPI & gRPC Backends

Turn OpenAPI/REST and gRPC services into typed, federated Cosmo subgraphs without writing boilerplate GraphQL servers.

## Step 0: Before You Start

> **Checks:** The checks named in this skill are steps for Claude, explained under "How to Do the Checks". Prefer a real tool the project already has over a review by eye, and tell the user which checks used a tool and which were a review. Never report a review as a tool result.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.
>
> **Optional tool:** If a check had to be a review and an exact result matters, you may mention once that WunderGraph's optional wg-skills tool can do it, and that the `wg-skills-cli` skill explains it. Use the tool only if the user asks for it.

## Decision Tree: Sidecar Plugin vs. Standalone gRPC Service

| Choose... | When... | Routing URL Pattern |
| :--- | :--- | :--- |
| **Sidecar Router Plugin** | Lightweight adapter co-located with Cosmo Router, low operational overhead, simple REST/data wrapping. | Managed locally by router plugin lifecycle |
| **Standalone gRPC Service** | Independent scaling, strict team ownership, existing gRPC microservice, or non-Go runtime. | **`dns:///service.namespace.svc:50051`** (never `http://`) |

## Workflow

1. **Generate a consumer-friendly GraphQL SDL skeleton from OpenAPI (preview first):**
   - Do the **SDL draft from OpenAPI** (for `./openapi.yaml`, save the composed schema as `./subgraphs/payments.graphql`, draft only).
   Refine the generated SDL for GraphQL consumers (clean camelCase fields, proper `@key(fields: "id")` entities, nullable error-tolerant fields) instead of blindly mirroring raw REST paths.
2. **Validate Cosmo Connect gRPC compatibility and routing URL:**
   - Do the **Connect compatibility check** (schema `./subgraphs/payments.graphql`, routing URL `dns:///payments:50051`, mode `standalone-grpc`).
   - If it fails: change an `http://` routing URL to `dns:///`, or remove unsupported `Subscription` root fields.
3. **Compile SDL to Protobuf v3 + `proto.lock`:**
   - Do the **Protobuf generation** (schema `./subgraphs/payments.graphql`, service `PaymentsService`, Go package `payments/v1`, save in `./proto`).
   Always commit `proto.lock` (including `reservedNumbers`) so later generations preserve Protobuf field/enum/union numbers and never reuse retired wire tags.
4. **Closed-loop verification gate:**
   - Do the **composition check** (SDL files in `./subgraphs`).
   Confirm both the **Connect compatibility check** and the **composition check** pass.

## How to Do the Checks

- **Composition check:** Compose all subgraph SDL files. If wgc is available, list them in a graph file and use wgc `router compose`, which works locally; otherwise use the project's own composition command. If there is neither, review the SDL files together: a non-key field defined in two subgraphs needs `@shareable` or `@override`, every field named in `@requires` or `@provides` needs `@external`, same-named types and inputs must agree, and every entity must be reachable through a `@key`. For a candidate file, use it in place of the subgraph's current one. For an excluded tag, confirm that no element with that tag is left in the client schema. The client schema is the composed schema without federation directives and `@inaccessible` elements.
- **SDL draft from OpenAPI:** Read the OpenAPI file and write the SDL: schemas become types, read operations become queries, and write operations become mutations with inputs. Show the draft before saving it.
- **Connect compatibility check:** Confirm that the schema has no `Subscription` root fields, that every entity has a `@key`, and that a standalone service's routing URL starts with `dns:///` or `static:///`.
- **Protobuf generation:** Use wgc `grpc-service generate` on the SDL. It writes the Protobuf file, the mapping, and the lock file. If wgc is not available, tell the user that this step needs it.

## High-Impact Pitfalls

- **Using `http://` instead of `dns:///` for gRPC routing URLs:** Standalone gRPC Connect subgraphs require gRPC resolver syntax (`dns:///host:port` or `static:///host:port`). HTTP URLs fail routing validation.
- **GraphQL Subscriptions over gRPC Connect:** Subscriptions are not supported directly over standard gRPC Connect subgraphs; hand off real-time event streams to `cosmo-streams` (EDFS).
- **Skipping `proto.lock`:** Regenerating `.proto` without locking field numbers silently breaks wire compatibility for running routers.

## References (Load Conditionally, 1 Hop Only)

- Read [references/sidecar-vs-service-and-grpc.md](references/sidecar-vs-service-and-grpc.md) ONLY when deciding plugin architecture, evolving `proto.lock`, or testing plugins without containers.
