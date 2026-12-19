# Query Plan Analysis & Monolith Decomposition

## 1. Reading a Query Plan Review
- Fetches: Total subgraph HTTP/gRPC round-trips planned for the operation.
- Entity hops: Dependent `_entities` or `@requires` fetches that execute sequentially after an upstream fetch.
- Subgraphs touched: Distinct subgraphs involved in resolving the selection set.
- **Goal:** Eliminate unnecessary sequential entity hops (e.g., jumping to 5 subgraphs just to compute one field).

## 2. Comparing Variants Before Shipping
Compare representative operations before committing a field move:

- Do the **query plan comparison** (SDL files in `./subgraphs`, with candidate `orders=./orders-candidate.graphql`, operations in `./operations`).

Look for fewer fetches or entity hops, and no operation that needs more.

## 3. Safe Monolith Decomposition Sequence
1. **Virtual split first:** Keep routing traffic to the monolith while carving logical subgraph boundaries and verifying composition locally.
2. **Co-locate hot join fields:** Use the **query plan comparison** to verify that moving a field does not introduce extra entity hops on high-traffic queries.
3. **Staged ownership transfer with `@override`:**
   - Implement the field in the new subgraph with `@override(from: "monolith")`.
   - Verify composition and response parity (**response comparison** (left `./monolith-resp.json`, right `./cosmo-resp.json`)).
   - Remove the field from the monolith only after traffic cutover is verified.
