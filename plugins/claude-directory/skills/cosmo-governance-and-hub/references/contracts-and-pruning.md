# Tag-Based Contracts & Safe Deprecation Pruning

## 1. Multi-Audience Contracts
Serve web, mobile, partner, and AI-agent views from a single subgraph set without duplicating graphs:
- Annotate restricted fields with `@tag(name: "internal")` or `@tag(name: "admin")`.
- Verify exclusions:
  - Do the **composition check** (SDL files in `./subgraphs`, excluding tag `internal`, excluding tag `admin`, save the client schema as `./agent-contract.graphql`).
- Verify that none of the excluded fields appear in `./agent-contract.graphql`.

## 2. Safe Unused-Field Pruning Loop
1. List all `@deprecated` fields across the graph.
2. Check live operation traffic over the full grace/retention window (watch for retention-window mismatches and rarely-run batch jobs or input-field usage gaps).
3. Remove only fields confirmed at zero traffic, do the **composition check** (SDL files in `./subgraphs`), and open a focused removal PR per subgraph.
