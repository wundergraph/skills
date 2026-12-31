---
name: cosmo-streams
description: >-
  Configure, validate, and debug Event-Driven Federated Subscriptions (EDFS /
  Cosmo Streams) backed by Kafka, NATS, or Redis: author @edfs__* directives,
  verify router events.providers, design resilient entity fields for stale IDs,
  and configure websocket settings. Use when building or debugging GraphQL
  subscriptions on Cosmo. Do not use for gRPC Connect subgraphs (use
  cosmo-connect) or general router tracing/caching (use cosmo-router-ops).
license: Apache-2.0
metadata:
  author: wundergraph
  version: "1.0.0"
---

# Cosmo Streams (EDFS): Event-Driven Federated Subscriptions

Connect Kafka, NATS, and Redis event streams directly to federated GraphQL subscriptions with verified provider configuration, resilient entity fields, and valid `websocket` transport settings.

## Step 0: Before You Start

> **Checks:** The checks named in this skill are steps for Claude, explained under "How to Do the Checks". Prefer a real tool the project already has over a review by eye, and tell the user which checks used a tool and which were a review. Never report a review as a tool result.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.
>
> **Optional tool:** If a check had to be a review and an exact result matters, you may mention once that WunderGraph's optional wg-skills tool can do it, and that the `wg-skills-cli` skill explains it. Use the tool only if the user asks for it.

## Workflow

1. **Design the EDFS schema per Cosmo EDFS composition rules:**
   - Use broker-specific directives and arguments:
     - **Kafka:** `@edfs__kafkaSubscribe(topics: ["..."], providerId: "...")` / `@edfs__kafkaPublish(topic: "...", providerId: "...")`
     - **NATS:** `@edfs__natsSubscribe(subjects: ["..."], providerId: "...")` / `@edfs__natsPublish(subject: "...", providerId: "...")` / `@edfs__natsRequest(subject: "...", providerId: "...")`
     - **Redis:** `@edfs__redisSubscribe(channels: ["..."], providerId: "...")` / `@edfs__redisPublish(channel: "...", providerId: "...")`
   - Cosmo EDFS requires a **non-null entity return type** on the `Subscription` root field (`Subscription.orderCreated: Order!`). Keep secondary resolved fields on the entity nullable so stale or deleted entity IDs degrade gracefully instead of crashing active streams.
2. **Validate EDFS directives against router `events.providers` across EVERY environment:**
   - Do the **event provider check** (schema `./subgraphs/events.graphql`, router config `./config.yaml`).
   - Fix every missing provider, unsupported directive, and missing channel argument (a missing provider ID in staging or prod breaks router config builds!).
3. **Validate router `websocket` configuration against upstream schema:**
   - Do the **router config check** (for `./config.yaml`).
   - Ensures the exact `websocket` top-level key is used (not `websockets` or `web_socket`).
4. **Closed-loop verification gate:**
   - Do the **composition check** (SDL files in `./subgraphs`).
   Confirm the **event provider check**, **router config check**, and the **composition check** all pass.

## How to Do the Checks

- **Composition check:** Compose all subgraph SDL files. If wgc is available, list them in a graph file and use wgc `router compose`, which works locally; otherwise use the project's own composition command. If there is neither, review the SDL files together: a non-key field defined in two subgraphs needs `@shareable` or `@override`, every field named in `@requires` or `@provides` needs `@external`, same-named types and inputs must agree, and every entity must be reachable through a `@key`. For a candidate file, use it in place of the subgraph's current one. For an excluded tag, confirm that no element with that tag is left in the client schema. The client schema is the composed schema without federation directives and `@inaccessible` elements.
- **Router config check:** Compare every key in the file with the Cosmo Router configuration schema for the router version in use, including its spelling and nesting. Flag unknown or deprecated keys, literal secrets, wildcard or client-supplied identity headers, missing authentication, timeouts under one second, and placeholder subgraph IDs in static execution configs. Starting the router locally with the file confirms the result.
- **Effective config:** Merge the overlay over the base file key by key, and show the merged result with secrets left as placeholders.
- **Event provider check:** List every `providerId` used in `@edfs__*` directives and confirm that the router config defines it under `events.providers` for the same broker. Confirm that each directive is a supported one and names its topics, subjects, or channels.

## High-Impact Pitfalls

- **Missing `providerId` in production router config:** Publishing an EDFS schema referencing `providerId: "orders-kafka"` when production's `events.providers.kafka` omits that ID breaks router startup/config reloads. Always validate against each environment's rendered overlay config (**effective config** -> **event provider check**).
- **Wrong broker argument name or unsupported broker:** Kafka uses `topics`/`topic`, NATS uses `subjects`/`subject`, and Redis uses `channels`/`channel` (SQS is not a Cosmo EDFS router provider).
- **Wrong WebSocket YAML key:** Cosmo Router expects `websocket:` (not `websockets:` or `web_socket:`).
- **Long-lived subscription token expiry:** Plan token refresh or re-authentication hooks for long-lived WebSocket connections and document message-mapping hooks when consuming proprietary broker payloads.

## References (Load Conditionally, 1 Hop Only)

- Read [references/edfs-brokers-and-debugging.md](references/edfs-brokers-and-debugging.md) ONLY when configuring Kafka/NATS/Redis message-mapping hooks, auth/filtering hooks, or WebSocket/SSE transport migration.
