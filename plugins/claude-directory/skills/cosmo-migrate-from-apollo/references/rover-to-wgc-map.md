# Rover to WunderGraph Cosmo CLI Mapping

| Apollo Rover Command | WunderGraph Cosmo Equivalent | Notes |
| :--- | :--- | :--- |
| rover `subgraph check` for `<graph>` (name `<sg>`, schema `<f>`) | wgc `subgraph check` for `<sg>` (namespace `<ns>`, schema `<f>`) | Add wg-skills `router compose` (dir `./subgraphs`) for fast local pre-check. |
| rover `subgraph publish` for `<graph>` (name `<sg>`, schema `<f>`, routing-url `<u>`) | wgc `subgraph publish` for `<sg>` (namespace `<ns>`, schema `<f>`, routing-url `<u>`) | Always run after subgraph deploy (`check -> deploy -> publish`). |
| rover `supergraph compose` (config `supergraph.yaml`) | wgc `router compose` (input `graph.yaml`, output `config.json`) | Produces deployable Cosmo Router execution configs; use wg-skills `router compose` (dir `./subgraphs`) for fast offline pre-checks. |
| rover `graph fetch` for `<graph>` | wgc `federated-graph fetch` for `<graph>` (namespace `<ns>`) | Supports `apollo-compatibility` when keeping Apollo Router during staged switch. |
| rover `persisted-queries publish` for `<graph>` (manifest `<f>`) | wg-skills `operations manifest` (file `<f>`) + wgc `operations push` | Preserves custom Apollo operation IDs. |

## Staged Cutover Pattern (Keep Apollo Router During Control-Plane Switch)
1. Publish all subgraphs into Cosmo Control Plane while Apollo Router continues serving live traffic.
2. Fetch Apollo-compatible supergraphs from Cosmo (`apollo-compatibility`) and verify composition parity.
3. Stand up Cosmo Router in shadow / percentage-split mode and compare responses with wg-skills `diff responses`.
4. Shift production traffic progressively and retire Apollo Router only after parity and error-rate gates stay green.
