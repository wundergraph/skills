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
compatibility: >-
  Works 100% offline with wg-skills >= 1.0.0 for EDFS directive validation,
  provider cross-checks, and router config validation.
metadata:
  author: wundergraph
  version: "1.0.0"
  min-cli-version: "1.0.0"
---

# Cosmo Streams (EDFS): Event-Driven Federated Subscriptions

Connect Kafka, NATS, and Redis event streams directly to federated GraphQL subscriptions with verified provider configuration, resilient entity fields, and valid `websocket` transport settings.

## Step 0: Preflight Check

- Run wg-skills `version`.

> **Using wg-skills:** The wg-skills checks named in this skill belong to WunderGraph's optional, separately obtained command-line tool (1.0.0 or later). Use it only if it is already available and the user agrees: before the first check in a conversation, say that it is a local WunderGraph tool and what it will check, and ask. Do not obtain or update it yourself. Run each check with the inputs listed, ask for JSON output, and set the environment variable WG_OFFLINE to 1 on every run so that the tool sends and downloads nothing. Use its built-in command reference only to look up syntax. If it is not available or the user declines, continue with the guidance here and tell the user which checks did not run.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.

## Workflow

1. **Design the EDFS schema per Cosmo EDFS composition rules:**
   - Use broker-specific directives and arguments:
     - **Kafka:** `@edfs__kafkaSubscribe(topics: ["..."], providerId: "...")` / `@edfs__kafkaPublish(topic: "...", providerId: "...")`
     - **NATS:** `@edfs__natsSubscribe(subjects: ["..."], providerId: "...")` / `@edfs__natsPublish(subject: "...", providerId: "...")` / `@edfs__natsRequest(subject: "...", providerId: "...")`
     - **Redis:** `@edfs__redisSubscribe(channels: ["..."], providerId: "...")` / `@edfs__redisPublish(channel: "...", providerId: "...")`
   - Cosmo EDFS requires a **non-null entity return type** on the `Subscription` root field (`Subscription.orderCreated: Order!`). Keep secondary resolved fields on the entity nullable so stale or deleted entity IDs degrade gracefully instead of crashing active streams.
2. **Validate EDFS directives against router `events.providers` across EVERY environment:**
   - Run wg-skills `edfs validate` (schema `./subgraphs/events.graphql`, router-config `./config.yaml`).
   - Exit `3` (`EDFS_VALIDATION_FAILED`): fix every `EDFS_MISSING_PROVIDER`, `EDFS_UNSUPPORTED_DIRECTIVE`, or `EDFS_MISSING_CHANNEL_ARG` (a missing provider ID in staging or prod breaks router config builds!).
3. **Validate router `websocket` configuration against upstream schema:**
   - Run wg-skills `router config validate` (file `./config.yaml`).
   - Ensures the exact `websocket` top-level key is used (not `websockets` or `web_socket`).
4. **Closed-loop verification gate:**
   - Run wg-skills `router compose` (dir `./subgraphs`).
   Confirm `edfs validate`, `router config validate`, and `router compose` all exit `0`.

## High-Impact Pitfalls

- **Missing `providerId` in production router config:** Publishing an EDFS schema referencing `providerId: "orders-kafka"` when production's `events.providers.kafka` omits that ID breaks router startup/config reloads. Always validate against each environment's rendered overlay config (`router config render` -> `edfs validate`).
- **Wrong broker argument name or unsupported broker:** Kafka uses `topics`/`topic`, NATS uses `subjects`/`subject`, and Redis uses `channels`/`channel` (SQS is not a Cosmo EDFS router provider).
- **Wrong WebSocket YAML key:** Cosmo Router expects `websocket:` (not `websockets:` or `web_socket:`).
- **Long-lived subscription token expiry:** Plan token refresh or re-authentication hooks for long-lived WebSocket connections and document message-mapping hooks when consuming proprietary broker payloads.

## References (Load Conditionally, 1 Hop Only)

- Read [references/edfs-brokers-and-debugging.md](references/edfs-brokers-and-debugging.md) ONLY when configuring Kafka/NATS/Redis message-mapping hooks, auth/filtering hooks, or WebSocket/SSE transport migration.
