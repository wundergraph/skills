# GraphQL Servers in Go, Python, JVM, and .NET

## gqlgen (Go, schema-first)

- Edit `schema.graphqls`, then run `go run github.com/99designs/gqlgen generate`. Never edit `generated.go`.
- Force a field resolver (for computed or loaded fields) with `resolver: true` under `models.<Type>.fields.<field>` in `gqlgen.yml`, or by leaving the field off the Go model.
- Build the server with `handler.New(generated.NewExecutableSchema(generated.Config{Resolvers: &graph.Resolver{}}))` and add transports explicitly (`transport.POST{}`, `transport.Websocket{}` for subscriptions).
- Put per-request state (user, loaders) in `context.Context` through HTTP middleware, and read it in resolvers with a typed accessor.
- Errors: return `*gqlerror.Error` with `Extensions` for expected errors; use `srv.SetErrorPresenter` to mask unexpected ones and `srv.SetRecoverFunc` so panics return a generic error.

## Strawberry (Python, code-first)

```python
@strawberry.type
class Order:
    id: strawberry.ID
    customer_id: strawberry.Private[str]

    @strawberry.field
    async def customer(self, info: strawberry.Info) -> "Customer":
        return await info.context["loaders"].customer.load(self.customer_id)
```

- Build the context per request (`context_getter` in the FastAPI `GraphQLRouter`, or `get_context` in other integrations) with the user and new `DataLoader` instances.
- Use `strawberry.Private` for fields the resolver needs but the schema must not expose.
- Add the `MaskErrors` extension to hide unexpected exception messages; raise errors for expected cases with a clear `extensions` code.
- Export the SDL (`strawberry export-schema app.schema:schema`) and commit it for review and CI.

## graphql-java, Netflix DGS, Spring for GraphQL (JVM)

- DGS: `@DgsComponent` classes with `@DgsQuery`, `@DgsMutation`, and `@DgsData(parentType = "Order", field = "customer")` for field resolvers; batch with `@DgsDataLoader` classes implementing `BatchLoader` or `MappedBatchLoader`.
- Spring for GraphQL: `@QueryMapping`, `@MutationMapping`, `@SchemaMapping(typeName = "Order")`, and `@BatchMapping` for batched field resolvers.
- Both are schema-first: SDL lives in `src/main/resources/schema/` (DGS) or `src/main/resources/graphql/` (Spring). DGS codegen generates types from it.
- Map exceptions with `DataFetcherExceptionResolverAdapter` (Spring) or a custom `DataFetcherExceptionHandler` (DGS) so unexpected exceptions return a generic error.

## Hot Chocolate (.NET, code-first or schema-first)

```csharp
builder.Services
    .AddGraphQLServer()
    .AddQueryType<Query>()
    .AddTypes()                 // source-generated type registration (v14+)
    .AddErrorFilter<ErrorFilter>();
```

- Resolvers are methods on type classes; inject services as method parameters. `[Parent]` gives the parent object in type extensions.
- Use source-generated DataLoaders (`[DataLoader]` on a static batch method, v14+) or `BatchDataLoader<TKey, TValue>` classes.
- `[UsePaging]`, `[UseProjection]`, `[UseFiltering]`, and `[UseSorting]` apply in that order; projections push selected fields to EF Core.
- Exception details are hidden unless `IncludeExceptionDetails` is on; keep it off outside development.
