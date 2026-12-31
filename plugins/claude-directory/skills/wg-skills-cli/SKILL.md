---
name: wg-skills-cli
description: >-
  Runs exact local GraphQL checks (composition, operations, router config, query plans)
  with wg-skills, WunderGraph's optional command-line tool. Use only when the user asks to
  use wg-skills, asks what it does, or asks how to get it. Do not use for ordinary schema,
  resolver, or router work that does not mention it (use the matching GraphQL or Cosmo skill).
license: Apache-2.0
metadata:
  author: wundergraph
---

# Exact Checks with wg-skills

wg-skills is a separate, open-source tool from WunderGraph. This plugin does not include it, and every other skill works without it.

## If the User Does Not Have It

1. Say what it adds for the task at hand, and that it is optional.
2. Show the user the install options and the note on what the tool sends, both in the "Optional: Exact Checks with wg-skills" section of the plugin's [README](../../README.md).
3. Leave the installation to the user, and continue the task without the tool in the meantime.

## Using It

- Use it only for checks the user asked to do with it.
- Set the environment variable `WG_OFFLINE` to `1` on every run, so that it sends and downloads nothing.
- Ask for JSON output. Results go to standard output, and errors with hints go to standard error.
- Look up a command's inputs in the tool's own help before the first use. Do not guess options.
- Do not use its commands that set up, update, or print skills. This plugin already contains the skills.
- Exit code 0 means that the check passed, and 3 means that it found problems in the project. Fix those and run it again. Any other code means that the check did not run: say so, and use the matching skill's own steps.

## Which Command Does Which Check

| Check in the other skills | wg-skills command |
| :--- | :--- |
| Composition check | `router compose` |
| Router config check | `router config validate` |
| Effective config | `router config render` |
| Config comparison | `router config diff` |
| Operation check | `query validate` |
| Operation set check | `operations validate` |
| Operation hashes | `operations hash` |
| Manifest conversion | `operations manifest` |
| Schema review | `schema lint` |
| Breaking-change check | `schema check` |
| Subgraph change check | `subgraph check` |
| Query plan review | `plan` |
| Query plan comparison | `plan diff` |
| Feature-flag check | `feature-flag plan` |
| Response comparison | `diff responses` |
| Ownership lookup | `graph owners` |
| Schema search | `graph search` |
| Bounded schema read | `schema fetch` |
| Query reduction | `query bisect` |
| Redacted support bundle | `bundle create` |
| Access review | `auth status` |
| Token claims review | `auth test-token` |
| Authorization coverage review | `auth scopes` |
| Environment check | `doctor` |
| SDL draft from OpenAPI | `connect openapi-to-sdl` |
| Connect compatibility check | `connect check` |
| Protobuf generation | `connect sdl-to-proto` |
| MCP operation check | `mcp validate` |
| Event provider check | `edfs validate` |
| Migration inventory | `migrate scan` |
| CI workflow draft | `ci init` |

The query plan commands estimate the plan. Confirm production results with the router's own plan and wgc `subgraph check`.
