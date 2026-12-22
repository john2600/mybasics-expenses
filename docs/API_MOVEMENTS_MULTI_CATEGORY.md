# `GET /movements` — several categories at once

> **Status:** Implemented · **Scope:** `GET /api/v1/movements` (and, partially,
> `GET /api/v1/movements/expenses`)
>
> **This is a breaking change for any client reading `GET /movements`.** The
> payload under `data` changed from an array to an object. Read [What breaks](#what-breaks)
> first; everything else is detail.

## Why

The endpoint could filter by **one** category or by none. You could ask "how much
did I spend on restaurants" or "show me everything", but not "how much did
restaurants **and** groceries cost me together" — the only way was two requests
and adding the numbers in the client.

Now `category_id` repeats, and the response carries both the per-category
subtotals and the sum across them.

## The request

`category_id` is a **repeatable** query parameter:

```http
GET /api/v1/movements?category_id=3&category_id=2
```

| Form | Meaning |
|---|---|
| `?category_id=3&category_id=2` | Both categories |
| `?category_id=3` | One category — unchanged behaviour |
| *(omitted)* | Every category |

Notes that matter when you build the URL:

- **Repeat the parameter; do not use a comma-separated list.** `?category_id=3,2`
  is rejected with `400`. Most HTTP clients do this for you — `URLSearchParams`
  with `append()`, Axios with `{ params: { category_id: [3, 2] } }` and the
  `paramsSerializer` set to repeat, Go's `url.Values.Add`.
- **Duplicates are collapsed.** `?category_id=4&category_id=4` behaves as a
  single `4`; no total is counted twice.
- **An empty occurrence is skipped.** `?category_id=&category_id=3` is treated as
  just `3`, which keeps a UI that always emits the parameter from failing when
  nothing is selected yet.
- **One bad value fails the whole request** with `400 invalid category_id`,
  rather than being dropped silently. A dropped value would return a total for a
  narrower set than was asked for, and the client could not tell.

The other filters are unchanged and combine freely: `type` (`I`/`E`),
`date_from`, `date_to`, `limit`.

## The response

```json
{
  "data": {
    "incomes": 12400,
    "expenses": 201900,
    "balance": -189500,
    "groups": [
      {
        "category": "Alimentacion",
        "incomes": 12400,
        "expenses": 132400,
        "balance": -120000,
        "movements": [
          {
            "id": 38,
            "category_id": 2,
            "category": "Alimentacion",
            "type": "E",
            "amount": 132400,
            "description": "Mercado quincenal",
            "date": "2026-12-10T00:00:00Z",
            "created_at": "2026-12-10T09:12:03Z",
            "updated_at": "2026-12-10T09:12:03Z"
          }
        ]
      },
      {
        "category": "Restaurante",
        "incomes": 0,
        "expenses": 69500,
        "balance": -69500,
        "movements": [ /* … */ ]
      }
    ]
  }
}
```

| Field | Type | Notes |
|---|---|---|
| `data.incomes` | number | Sum of the `type: "I"` movements across every node. |
| `data.expenses` | number | Sum of the `type: "E"` movements across every node. **This is the "how much did these categories cost" figure.** |
| `data.balance` | number | `incomes - expenses`. Negative when the set spent more than it brought in. |
| `data.groups` | array | The nodes to render, one by one. Always an array — `[]` when nothing matches, **never `null`**. |
| `data.groups[].category` | string | Category name, or the literal `all_categories` (see below). |
| `data.groups[].incomes` / `.expenses` / `.balance` | number | The same three figures for **this** node's movements only. |
| `data.groups[].movements` | array | The movements, newest first (`date DESC, hour DESC`). |

### Income and expense are never added together

A single "total" covering both types would be meaningless — they move money in
opposite directions, so a 3,000,000 salary plus 201,900 of spending is not
3,201,900 of anything. Hence three figures instead of one.

This matters more than it looks, because **a category is not intrinsically income
or expense**: `type` is a column on `movements` and the `categories` table has no
type at all. Nothing stops a spending category from holding an `I` movement — a
refund booked against groceries is the normal case — so even a single node
carries both figures. In the example above, Alimentacion has 132,400 of expense
and a 12,400 refund, netting to -120,000.

`balance` is always `incomes - expenses`, the same definition and sign as
`GET /balance`, so the two endpoints speak one vocabulary.

**Consistency guarantees**, enforced by tests at every level:

- `data.balance == data.incomes - data.expenses`
- `groups[].balance == groups[].incomes - groups[].expenses`, for every node
- `data.incomes == Σ groups[].incomes`, and the same for `expenses`
- each node's figures equal the sum of the movements it actually holds

The response-level figures are rolled up **from the nodes**, not recomputed from
the movements, so the two cannot drift apart.

### The three cases

| Request | `groups` | Top-level figures |
|---|---|---|
| Several categories | One node per category | Sum across all of them |
| One category | One node for it | That node's figures |
| No `category_id` | **A single node** with `category: "all_categories"` | Everything |

The unfiltered case is deliberately **one** node, not one per category: the UI
renders "all categories" the same way it renders a single selected one, so there
is no separate code path. The movements inside still carry their own `category`
field, so a client that wants the breakdown can regroup locally without a second
request.

### Ordering

Nodes are sorted **by category name**, not by the order the ids appear in the
URL. Requesting `?category_id=3&category_id=2` (Restaurante, then Alimentacion)
returns Alimentacion first.

This is intentional: the grouping is built from a map, whose iteration order is
random in Go, so without sorting the nodes would reshuffle between two identical
requests and the rendering would jump around. If the UI needs the user's own
selection order, reorder client-side against the id list you sent — or ask and we
will change it server-side.

## What breaks

`data` was an array of groups, and each group had a single `total`. It is now an
object, and `total` is gone in favour of three figures.

```js
// Before
const groups = res.data.data;
groups.forEach(g => render(g.category, g.total));

// After
const { incomes, expenses, balance, groups } = res.data.data;
renderHeader({ incomes, expenses, balance });
groups.forEach(g => render(g.category, g.expenses));  // not g.total
```

Three things to check in an existing client:

1. **Anything indexing `data[0]` or iterating `data`** must move to
   `data.groups`. A client that iterates `data` directly will now iterate the
   object's keys, or throw.
2. **`total` no longer exists**, on the response or on a node. For a spending
   screen the replacement is `expenses`; for a net figure it is `balance`.
   Reading `.total` now yields `undefined`, which in JS will quietly render as
   `NaN` once it reaches arithmetic — worth grepping for.
3. **The unfiltered list no longer comes pre-split by category.** If a screen
   relied on `GET /movements` with no filter to get one node per category, it now
   receives a single `all_categories` node. Either pass the category ids
   explicitly, or group `movements` locally by their `category` field.

There is no version negotiation and no compatibility flag: the old shape is gone.

## `GET /movements/expenses`

This endpoint shares the same filter parsing, so it **also** accepts repeated
`category_id` now:

```http
GET /api/v1/movements/expenses?category_id=3&category_id=2
```

Its response shape is **unchanged** — still `{ total, movements }`, flat, with no
per-category breakdown. Only the set of expenses it covers got wider. Use
`/movements` when you need the split, `/movements/expenses` when you need a flat
list with one total.

## Edge cases worth knowing

Two behaviours that are easy to mistake for bugs when building against this.

**`limit` is applied before grouping.** It becomes a SQL `LIMIT`, so it caps the
*rows*, not the nodes. `?category_id=3&category_id=2&limit=2` can come back with
only the Restaurante node — Alimentacion was asked for, its rows fell outside the
limit, and it is simply absent from `groups`. The figures then describe only the
rows that came back, not the full selection. If a screen paginates and also shows
totals, those totals are page totals. Avoid combining `limit` with a
multi-category selection unless that is what you mean.

**A category with no movements produces no node.** Filtering by a category that
has nothing in range returns `groups: []`, not a node with zeros. Selecting two
categories where one is empty gives **one** node, not two. A UI that wants to
show "Alimentacion: 0" has to fill the gap itself, by reconciling `groups`
against the ids it requested.

## Where this lives in the code

| Layer | File | What it does |
|---|---|---|
| Model | `internal/movement/model.go` | `Filter.CategoryIDs []int64`, `Totals{Incomes, Expenses, Balance}` with its `add`/`addTotals` helpers, `GroupedList`, `AllCategoriesLabel` |
| Handler | `internal/movement/handler.go` | `parseFilter` reads the repeated parameter, deduplicates, rejects bad values |
| Repository | `internal/movement/repository.go` | One id stays `category_id = ?`; several become `IN (?, …)`, values passed as arguments |
| Service | `internal/movement/service.go` | Builds the nodes and sums them |

## Related

- [../README.md](../README.md) — endpoint table and curl examples.
- [FEATURES.md](FEATURES.md) — the functionality catalog.
- `GET /balance` — where `incomes`, `expenses` and `balance` are defined for the
  whole account; this endpoint reuses those names and that sign deliberately.
