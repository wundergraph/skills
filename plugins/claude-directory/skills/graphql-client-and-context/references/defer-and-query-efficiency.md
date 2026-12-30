# Adopting `@defer` & Eliminating Client Waterfalls

## 1. Consolidating Waterfall Queries
- Prefer one co-located GraphQL operation per screen/route using component-scoped fragments instead of firing 4–6 sequential queries on mount.
- Do the **query plan review** (SDL files in `./subgraphs`, operation `./page.graphql`) to count fetches and entity hops; avoid selecting slow leaf fields from distant subgraphs unless the UI renders them immediately.

## 2. `@defer` Verification Checklist
1. Confirm the **operation check** passes and finds `@defer` in the operation.
2. Ensure the HTTP client sends `Accept: multipart/mixed; deferSpec=20220824, application/json` and inspects the `Content-Type` header on incremental multipart chunks.
3. Verify auth headers and error propagation under `@defer`: a non-null error inside a deferred fragment can truncate that incremental patch if not isolated behind a nullable boundary.
4. Trial `@defer` on a single slow below-the-fold fragment (e.g., recommendations or reviews) and compare traces before rolling out broadly.
