---
name: graphql-testing
description: >-
  Creates and reviews GraphQL tests: resolver unit tests, in-process operation
  execution, federated _entities tests, schema-typed MSW mocks for
  Vitest/Jest/Playwright, authorization, partial-error, and null-bubbling cases.
  Use when adding, fixing, or mocking GraphQL tests on the server or client. Do
  not use for CI schema publishing (use cosmo-schema-ci).
license: Apache-2.0
metadata:
  author: wundergraph
  version: "1.0.0"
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
2. Validate it against the schema before running tests (optional):
   - Do the **operation check** (schema `./schema.graphql`, operation `./tests/get-order.graphql`, variables `./tests/vars.json`).
   For a directory of test or client operations:
   - Do the **operation set check** (schema `./schema.graphql`, operations in `./tests/operations`).
3. Write the test with the recipe for the framework, run it, and check that it fails when the behaviour is broken (remove the auth check or the field, and confirm the test catches it).
4. For SDL changes, diff the old and new schema and test every operation that touches a dangerous or breaking change:
   - Do the **breaking-change check** (base `./schema.base.graphql`, candidate `./schema.graphql`).

> **Checks:** The checks named in this skill are steps for Claude, explained under "How to Do the Checks". Prefer a real tool the project already has over a review by eye, and tell the user which checks used a tool and which were a review. Never report a review as a tool result.
>
> **Changes to shared systems:** Commands from wgc, WunderGraph's Cosmo command-line tool, can contact the user's Cosmo control plane. Before running one that does, or any step that publishes, promotes, rolls back, disables, or deletes something outside the local project, show the user the exact action and its target, and wait for their approval.
>
> **Optional tool:** If a check had to be a review and an exact result matters, you may mention once that WunderGraph's optional wg-skills tool can do it, and that the `wg-skills-cli` skill explains it. Use the tool only if the user asks for it.

## How to Do the Checks

- **Operation check:** Validate the operation against the client schema with the project's GraphQL library, code generator, or linter. Check that every field and argument exists, variable types match exactly (including custom scalars), required variables are present, and fragments fit their types. Report missing fields by type and name, and whether the operation uses `@defer`.
- **Operation set check:** Do the operation check for every file in the folder, with the project's GraphQL code generator or linter where it has one, and list the failures by file.
- **Breaking-change check:** Compare the base and candidate SDL with the project's schema diff tool, or type by type. Removed fields, types, or enum values, changed field types, and new required arguments or input fields are breaking. New enum values and new union members are dangerous.

## High-Impact Pitfalls

- **Snapshotting whole responses with volatile fields:** normalize timestamps and generated IDs before comparing, or the snapshot gets updated without review.
- **Mocks that drift from the schema:** hand-written JSON mocks keep passing after a field is renamed. Type them with codegen output or build them from the schema.
- **Missing `__typename` in client mocks:** normalized caches (Apollo Client, urql graphcache) need `__typename` on every object to store and read them.
- **Testing through the network by default:** HTTP-level tests are slower and flakier; keep them for transport, auth headers, CSRF, and persisted operations.

## References (Load Conditionally, 1 Hop Only)

- Read [references/server-test-recipes.md](references/server-test-recipes.md) ONLY when writing in-process server tests or federated `_entities` tests.
- Read [references/client-mocking.md](references/client-mocking.md) ONLY when mocking GraphQL in client unit, component, or end-to-end tests.
