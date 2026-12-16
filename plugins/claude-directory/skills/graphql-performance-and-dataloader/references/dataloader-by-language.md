# DataLoader by Language and Framework

## JavaScript / TypeScript (`dataloader`)

```ts
export function createLoaders(db: Db) {
  return {
    customerById: new DataLoader<string, Customer | null>(async (ids) => {
      const rows = await db.customer.findMany({ where: { id: { in: [...ids] } } });
      const byId = new Map(rows.map((r) => [r.id, r]));
      return ids.map((id) => byId.get(id) ?? null);      // same length, same order
    }, { maxBatchSize: 500 }),
    ordersByCustomerId: new DataLoader<string, Order[]>(async (ids) => {
      const rows = await db.order.findMany({ where: { customerId: { in: [...ids] } } });
      const groups = new Map<string, Order[]>();
      for (const r of rows) groups.set(r.customerId, [...(groups.get(r.customerId) ?? []), r]);
      return ids.map((id) => groups.get(id) ?? []);
    }),
  };
}
```

Call `createLoaders` in the server's context function, once per request.

Apollo Federation subgraph (`@apollo/subgraph`), batching entity lookups:

```ts
Product: {
  __resolveReference: (ref: { id: string }, ctx: Ctx) => ctx.loaders.productById.load(ref.id),
}
```

Pothos: `@pothos/plugin-dataloader` (`loadableObject`, `t.loadable`). NestJS: create loaders in the GraphQL module `context` factory.

## Go

- gqlgen recommends `github.com/vikstrous/dataloadgen` (generic) or `github.com/graph-gophers/dataloader/v7`.
- Add loaders to the request context in HTTP middleware, and read them in resolvers through a typed accessor.

```go
loader := dataloadgen.NewLoader(func(ctx context.Context, ids []string) ([]*model.Customer, []error) {
    rows, err := repo.CustomersByIDs(ctx, ids)
    // build a map by ID, then return results and errors in the order of ids
}, dataloadgen.WithWait(time.Millisecond))
```

## Python (Strawberry)

```python
async def load_customers(keys: list[str]) -> list[Customer | None]:
    rows = await repo.customers_by_ids(keys)
    by_id = {r.id: r for r in rows}
    return [by_id.get(k) for k in keys]

def get_context() -> dict:
    return {"loaders": Loaders(customer=DataLoader(load_fn=load_customers))}
```

Graphene and Ariadne use `aiodataloader` with the same contract.

## JVM

- DGS: a `@DgsDataLoader(name = "customers")` class implementing `MappedBatchLoader<String, Customer>`; in the data fetcher, `dfe.getDataLoader("customers").load(id)`. `MappedBatchLoader` returns a map, so missing keys are handled for you.
- Spring for GraphQL: `@BatchMapping` on a controller method that takes `List<Order>` and returns `Map<Order, Customer>`.

## .NET (Hot Chocolate)

```csharp
[DataLoader]
public static async Task<IReadOnlyDictionary<int, Customer>> GetCustomerByIdAsync(
    IReadOnlyList<int> ids, AppDbContext db, CancellationToken ct)
    => await db.Customers.Where(c => ids.Contains(c.Id)).ToDictionaryAsync(c => c.Id, ct);
```

The source generator (v14+) creates an `ICustomerByIdDataLoader` to inject into resolvers.
