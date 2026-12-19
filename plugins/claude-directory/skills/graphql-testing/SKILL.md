---
name: graphql-testing
description: >-
  Creates and reviews GraphQL tests: resolver unit tests, in-process operation
  execution, federated _entities tests, schema-typed MSW mocks for
  Vitest/Jest/Playwright, authorization, partial-error, and null-bubbling cases.
  Use when adding, fixing, or mocking GraphQL tests on the server or client. Do
  not use for CI schema publishing (use cosmo-schema-ci).
license: Apache-2.0
compatibility: >-
  Framework-agnostic guidance; optional offline schema and operation checks with wg-skills >= 1.0.0.
metadata:
  author: wundergraph
  version: "1.0.0"
  min-cli-version: "1.0.0"
---

# GraphQL Testing: Server, Client, and Schema

Test GraphQL at the layer where the behaviour lives, execute real operations in-process, and assert whole responses, including `errors`.

## Step 0: Pick the Test Layer

| What changed | Test layer | Load Reference Only If Needed |
| :--- | :--- | :--- |
| Business logic behind a resolver | Unit test the service, without GraphQL | — |
| Resolver wiring, auth, nullability, errors | In-process operation execution against the real schema | `references/server-test-recipes.md` |
| A federated entity or `@key` | `_entities` operation against the subgraph | `references/server-test-recipes.md` |
| UI component or hook that runs an operation | Client test with mocked GraphQL responses | `references/client-mocking.md` |
| SDL change | Breaking-change diff plus operation validation (below) | — |
| N+1 regression | Statement-count test | Use `graphql-performance-and-dataloader` |

Use the project's existing test runner (Vitest, Jest, Go's standard test runner, pytest, JUnit, xUnit). Do not add a new one.

## Rules

- **Execute operations, not resolver functions:** calling a resolver directly skips validation, argument coercion, nullability, and error handling. Run the operation through the schema in-process; start an HTTP server only to test middleware.
- **Assert the whole response:** compare `data` and `errors` together with exact equality. A test that checks only `data.order.id` misses an `errors` entry that nulled a sibling field.
- **Assert errors by `extensions.code` and `path`,** not by message text, which may be masked or translated.
- **Cover the unhappy paths for every new field:** unauthenticated, authenticated but not allowed (no data leaks in `data` or error messages), not found, invalid input, and a failing dependency.
- **Test null bubbling:** when a dependency fails behind a non-null field, assert which ancestor becomes `null` and that `errors[].path` points at the failing field.
- **Build context per test:** construct the same context the server builds (user, fresh loaders, fake services), so tests do not share loader caches.
- **Typed mocks from the schema:** generate client mocks from the schema or codegen types, so they break when the schema changes.

## Workflow

1. Write the operation the test will run in a `.graphql` file or a tagged string, with named operations and typed variables.
2. Validate it against the schema before running tests (optional, offline):
   - Run wg-skills `query validate` (schema `./schema.graphql`, operation `./tests/get-order.graphql`, variables `./tests/vars.json`).
   For a directory of test or client operations:
   - Run wg-skills `operations validate` (schema `./schema.graphql`, ops-dir `./tests/operations`).
3. Write the test with the recipe for the framework, run it, and check that it fails when the behaviour is broken (remove the auth check or the field, and confirm the test catches it).
4. For SDL changes, diff the old and new schema and test every operation that touches a dangerous or breaking change:
   - Run wg-skills `schema check` (base `./schema.base.graphql`, candidate `./schema.graphql`).

> **Using wg-skills:** The wg-skills checks named in this skill belong to WunderGraph's optional, separately obtained command-line tool (1.0.0 or later). Use it only if it is already available and the user agrees: before the first check in a conversation, say that it is a local WunderGraph tool and what it will check, and ask. Do not obtain or update it yourself. Run each check with the inputs listed, ask for JSON output, and set the environment variable WG_OFFLINE to 1 on every run so that the tool sends and downloads nothing. Use its built-in command reference only to look up syntax. If it is not available or the user declines, continue with the guidance here and tell the user which checks did not run.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.

## High-Impact Pitfalls

- **Snapshotting whole responses with volatile fields:** normalize timestamps and generated IDs before comparing, or the snapshot gets updated without review.
- **Mocks that drift from the schema:** hand-written JSON mocks keep passing after a field is renamed. Type them with codegen output or build them from the schema.
- **Missing `__typename` in client mocks:** normalized caches (Apollo Client, urql graphcache) need `__typename` on every object to store and read them.
- **Testing through the network by default:** HTTP-level tests are slower and flakier; keep them for transport, auth headers, CSRF, and persisted operations.

## References (Load Conditionally, 1 Hop Only)

- Read [references/server-test-recipes.md](references/server-test-recipes.md) ONLY when writing in-process server tests or federated `_entities` tests.
- Read [references/client-mocking.md](references/client-mocking.md) ONLY when mocking GraphQL in client unit, component, or end-to-end tests.
