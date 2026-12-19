# Schema Proposals, Hub Sync & House Lint Rules

## 1. Dream Query -> Proposal -> Owning Repo PR
1. Start from the consumer's desired GraphQL operation (`dream.graphql`).
2. Do the **operation check** (SDL files in `./subgraphs`, operation `./dream.graphql`) to extract exact missing fields.
3. Do the **ownership lookup** (SDL files in `./subgraphs`, coordinate `<ParentType>`) to route the proposal to the owning subgraph repository.
4. Once approved in Hub/Cosmo, implement the exact approved SDL diff in the owning repo and verify the **schema review** (including Relay pagination) + **composition check** pass.

## 2. Hub & Git Sync Hygiene
- Keep one explicit source of truth per subgraph SDL path in Git (schema-first or exported code-first artifact).
- Verify Hub namespace-to-Cosmo mapping matches the production CI namespace before enabling proposal publish gating.
