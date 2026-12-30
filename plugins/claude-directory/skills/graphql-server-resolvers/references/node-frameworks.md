# Node.js GraphQL Servers: Apollo Server, Yoga, Pothos, NestJS

Check the major version in use first; APIs below match current majors (Apollo Server 4+, Yoga 5, Pothos 4, `@nestjs/graphql` 12+).

## Apollo Server (schema-first)

```ts
const server = new ApolloServer<Ctx>({ typeDefs, resolvers });
const { url } = await startStandaloneServer(server, {
  context: async ({ req }) => ({
    user: await authenticate(req.headers.authorization),
    loaders: createLoaders(),          // new loaders per request
  }),
});
```

- Resolver signature: `(parent, args, contextValue, info)`.
- Generate resolver types with GraphQL Code Generator (`typescript` + `typescript-resolvers`, `contextType` and `mappers` set) so parent types match what the parent resolver returns.
- Unexpected errors: use `formatError` to log the original error and return a generic message with `extensions.code`. Set `includeStacktraceInErrorResponses: false` explicitly if deployed environments do not run Node in production mode.
- Expected client errors: throw `GraphQLError` with `extensions: { code: 'FORBIDDEN' }`, or return a payload union.

## GraphQL Yoga

```ts
const yoga = createYoga<ServerCtx, UserCtx>({
  schema: createSchema({ typeDefs, resolvers }),
  context: async ({ request }) => ({ user: await authenticate(request), loaders: createLoaders() }),
});
```

- Yoga masks unexpected errors by default (`maskedErrors: true`); only `GraphQLError` instances reach the client unchanged. Keep masking on in production.
- Envelop plugins add cross-cutting behaviour (auth, tracing, depth limits); prefer them to wrapping every resolver.
- Subscriptions work over SSE out of the box; add `graphql-ws` only when clients need WebSocket.

## Pothos (code-first, TypeScript)

```ts
const builder = new SchemaBuilder<{ Context: Ctx }>({ plugins: [DataloaderPlugin] });
builder.objectType(Order, {
  name: 'Order',
  fields: (t) => ({
    id: t.exposeID('id'),
    customer: t.field({ type: Customer, resolve: (order, _args, ctx) => ctx.loaders.customer.load(order.customerId) }),
  }),
});
export const schema = builder.toSchema();
```

- Print the schema (`printSchema(schema)`) to a committed `schema.graphql` and diff it in CI.
- The dataloader and Prisma plugins remove most hand-written loaders; prefer them when the project already uses them.

## NestJS (`@nestjs/graphql`)

```ts
@Resolver(() => Order)
export class OrderResolver {
  constructor(private readonly orders: OrderService) {}

  @Query(() => Order, { nullable: true })
  order(@Args('id', { type: () => ID }) id: string, @Context() ctx: Ctx) {
    return this.orders.findForUser(id, ctx.user);
  }

  @ResolveField(() => Customer)
  customer(@Parent() order: Order, @Context() ctx: Ctx) {
    return ctx.loaders.customer.load(order.customerId);
  }
}
```

- Code-first uses `autoSchemaFile`; schema-first uses `typePaths` plus generated typings. Keep whichever the project uses.
- Create loaders in the GraphQL module's `context` factory, or in a request-scoped provider. Request-scoped providers make every injecting provider request-scoped too, so the context factory is usually cheaper.
- Guards (`@UseGuards`) protect resolver entry points; still enforce object-level access in the service.
