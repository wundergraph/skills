# Canary Traffic Routing & Feature-Flag Hygiene

## 1. Progressive Ramp & Verification
1. Verify canary routing end-to-end by sending `X-Feature-Flag: <flag-name>` (or configured cookie/header) in staging/UAT smoke tests.
2. Enable response header reflection in router config if monitoring needs to verify which feature flag served each request.
3. Generate client types against the flagged supergraph (**composition check** (SDL files in `./subgraphs`, with candidate `<sg=feature.graphql>`, save the client schema as `./client-flag.graphql`)) before shipping canary frontend builds.

## 2. Stale-Flag Cleanup Discipline
- Maintain an owner and expiration date for every feature flag.
- After promoting a feature subgraph to its base subgraph, disable and remove the flag and trigger recomposition so unused execution configs are garbage-collected.
