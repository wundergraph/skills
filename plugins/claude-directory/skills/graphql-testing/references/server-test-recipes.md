# In-Process Server Test Recipes

## Apollo Server

```ts
const res = await server.executeOperation(
  { query: GET_ORDER, variables: { id: 'o1' } },
  { contextValue: { user: testUser, loaders: createLoaders(fakeDb) } },
);
assert(res.body.kind === 'single');
expect(res.body.singleResult).toEqual({ data: { order: { id: 'o1', status: 'OPEN' } } });
```

## GraphQL Yoga

```ts
const res = await yoga.fetch('http://yoga/graphql', {
  method: 'POST',
  headers: { 'content-type': 'application/json', authorization: 'Bearer test' },
  body: JSON.stringify({ query: GET_ORDER, variables: { id: 'o1' } }),
});
expect(await res.json()).toEqual({ data: { order: { id: 'o1', status: 'OPEN' } } });
```

Plain `graphql-js` schemas: `await graphql({ schema, source, variableValues, contextValue })`.

## gqlgen (Go)

```go
srv := handler.New(generated.NewExecutableSchema(generated.Config{Resolvers: &graph.Resolver{Repo: fakeRepo}}))
srv.AddTransport(transport.POST{})
c := client.New(srv)

var resp struct{ Order struct{ ID, Status string } }
c.MustPost(`query { order(id: "o1") { id status } }`, &resp, client.AddHeader("Authorization", "Bearer test"))
assert.Equal(t, "OPEN", resp.Order.Status)
```

Use `c.Post` (not `MustPost`) to assert on errors; it returns them as a JSON error that includes the `path`.

## Strawberry (Python)

```python
result = await schema.execute(GET_ORDER, variable_values={"id": "o1"}, context_value=make_context(user))
assert result.errors is None
assert result.data == {"order": {"id": "o1", "status": "OPEN"}}
```

## JVM

- DGS: inject `DgsQueryExecutor` in a `@SpringBootTest` (or `@EnableDgsTest`) and call `executeAndExtractJsonPath(query, "data.order.status")`, or `execute(query)` to check `errors`.
- Spring for GraphQL: `@GraphQlTest(OrderController.class)` with `GraphQlTester`: `graphQlTester.document(query).execute().path("order.status").entity(String.class).isEqualTo("OPEN")`.

## Hot Chocolate (.NET)

```csharp
var executor = await new ServiceCollection()
    .AddSingleton(fakeRepo)
    .AddGraphQLServer().AddQueryType<Query>().AddTypes()
    .BuildRequestExecutorAsync();
var result = await executor.ExecuteAsync("{ order(id: 1) { id status } }");
result.ToJson().MatchSnapshot();
```

## Federated Entities (`_entities`)

Each entity a subgraph resolves needs a test that the router-style call works:

```graphql
query ($representations: [_Any!]!) {
  _entities(representations: $representations) {
    ... on Product { id name price }
  }
}
```

Variables: `{"representations": [{"__typename": "Product", "id": "p1"}, {"__typename": "Product", "id": "missing"}]}`. Assert that results come back in representation order, that an unknown key returns `null` (not an error for the whole list), and that the reference resolver batches (one backend call for both).
