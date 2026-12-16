# Mocking GraphQL in Client Tests

## MSW (Mock Service Worker, v2)

```ts
import { graphql, HttpResponse } from 'msw';
import { setupServer } from 'msw/node';

const server = setupServer(
  graphql.query('GetOrder', ({ variables }) =>
    HttpResponse.json({ data: { order: { __typename: 'Order', id: variables.id, status: 'OPEN' } } }),
  ),
);
beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());
```

- Match by operation name, so every client operation needs a unique name.
- Type handlers with codegen output (`graphql.query<GetOrderQuery, GetOrderQueryVariables>`) so mocks break when the schema changes.
- Test error states: `HttpResponse.json({ data: { order: null }, errors: [{ message: 'Forbidden', path: ['order'], extensions: { code: 'FORBIDDEN' } }] })`.
- Playwright: use `page.route('**/graphql', ...)` and branch on the request's `operationName`, or run MSW in the browser.

## Schema-Generated Mocks

`@graphql-tools/mock` builds a mocked executable schema from SDL; override only the fields the test cares about:

```ts
const schema = addMocksToSchema({
  schema: makeExecutableSchema({ typeDefs }),
  mocks: { DateTime: () => '2026-01-01T00:00:00Z' },
});
```

Provide mocks for every custom scalar, or the defaults return strings that fail client parsing.

## Framework Helpers

- Apollo Client: `MockedProvider` with `mocks: [{ request: { query, variables }, result: { data } }]`. Variables must match exactly, and responses need `__typename` unless `addTypename={false}` (which also hides cache bugs).
- urql: a mock `Client` whose `executeQuery` returns `fromValue({ data })` (wonka).
- Relay: `createMockEnvironment()` and `MockPayloadGenerator` from `relay-test-utils`.
