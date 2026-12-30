# Automated Query Bisection & Redacted Support Bundles

## 1. Automated Selection-Set Bisection
Instead of manually deleting fields from a multi-thousand-line query:
1. Do the **query reduction** (operation `./failing.graphql`, schema `./schema.graphql`) (or fail-on-substring `<field>` to isolate a target branch).
2. Record the original field count, the remaining field count, and the minimal query.
3. Re-verify the minimal query against both routers and diff JSON outputs with the **response comparison** (left `./baseline.json`, right `./candidate.json`).

## 2. Redacted Support Bundle Checklist
Always include via the **redacted support bundle** (include `...`, with secrets replaced, save as `./support-bundle.json`):
- Router version and CLI version
- Minimal bisected operation (not the full production query)
- Redacted router `config.yaml` (all Bearer tokens, API keys, JWTs, and emails scrubbed)
- Exact response diff output (**response comparison**)
