# Subscriptions, File Uploads, and Error Handling

## Subscriptions

- Transports: use `graphql-ws` (protocol `graphql-transport-ws`) for WebSocket, or GraphQL over SSE (`graphql-sse`, built into Yoga). `subscriptions-transport-ws` is unmaintained; migrate clients and server together.
- Authenticate in the connection handshake (`connectionParams` in `graphql-ws`, headers for SSE) and re-check authorization per event; a token can expire during a long-lived subscription.
- Back the subscription with a shared pub/sub (Redis, NATS, Kafka, Postgres `LISTEN`) once there is more than one server instance. An in-memory `PubSub` only reaches clients on the same process.
- Filter events per subscriber on the server (`withFilter` or the framework's equivalent); never broadcast every event and filter on the client.
- Router-level event-driven subscriptions in WunderGraph Cosmo belong in `cosmo-streams`.

## File Uploads

- Prefer signed upload URLs: a mutation returns a pre-signed object storage URL, the client uploads directly, and a second mutation confirms the key. This keeps large bodies out of the GraphQL server.
- If multipart uploads (GraphQL multipart request spec) are required, enable CSRF prevention: multipart is a "simple" request that browsers send cross-origin without preflight. Apollo Server's `csrfPrevention` and Yoga's CSRF plugin require a non-simple header.
- Limit file size and count in the upload middleware, and stream uploads instead of buffering them in memory.

## Error Handling

- Expected errors the client handles (not found, validation, business rules): return them as data (payload union or `errors` field) or as a `GraphQLError` with a stable `extensions.code`.
- Unexpected errors: log the original with a correlation ID, return a generic message with the same ID in `extensions`, and keep framework masking on.
- Partial results: an error in one field does not fail the whole response. The field becomes `null` (or the nearest nullable parent), the response carries both `data` and `errors`, and each error has a `path`.
- Never put SQL, stack traces, internal hostnames, or tokens in `message` or `extensions`.
