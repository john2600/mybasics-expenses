# Features

What MyBasics-Expenses does today. This is the functionality catalog; for how it
is built see [`ARCHITECTURE.md`](ARCHITECTURE.md), and for a runnable walkthrough
see [`user_flow_smoke_test.md`](user_flow_smoke_test.md).

All routes are under the base path `/api/v1`. Responses are wrapped in a standard
`Envelope { data, error, message }`.

---

## Authentication & users

Token-based authentication (`Authorization: Bearer <token>`). Passwords are hashed
with bcrypt (cost 12) — never stored in plaintext; only the SHA-256 hash of each
token is stored, never the plaintext. The legacy cookie-session login
(`alexedwards/scs`) still exists but is **being deprecated** — protected endpoints
now validate the token, not the cookie.

| Method | Route | Auth | Description |
|---|---|---|---|
| POST | `/user` | Public | Register a user; issues an activation token + welcome email |
| GET | `/user/activate` | Public (token in query) | Activate the account via the emailed link |
| POST | `/tokens/authentication` | Public | **Login**: verify `email`+`password`, return an `authentication_token` (24 h) |
| POST | `/tokens/logout` | Bearer | **Logout**: delete all the user's authentication tokens (logs out every device) |
| POST | `/change_password` | Bearer | Change password; re-verifies the current password |
| — | *(all financial routes)* | Bearer + activated | Movements, balance, incomes, reports, analytics, categories |
| POST | `/user/login` | Public | *(Legacy)* cookie-session login — being deprecated |
| POST | `/user/logout` | Session | *(Legacy)* destroy the cookie session |

- **Flow:** register → activate (emailed token) → `POST /tokens/authentication` to
  get a token → send `Authorization: Bearer <token>` on protected requests.
- **Middlewares:** `authenticate` resolves identity (anonymous or the token's user)
  on every request, then one of two guards runs depending on the route:
  `RequireAuthentication` rejects anonymous callers, and
  `RequireActivatedUserForThisEndpoint` composes it with an activation check.
  Both, and the legacy `RestrictEndpoint` (session), feed the same user-id
  context, so handlers are agnostic to the auth method.
- **Two protection tiers:** `/tokens/logout`, `/change_password` and
  `/user/logout` need only a valid token — a user who registered but never
  activated still has to be able to log out and change their password. Every
  route that touches financial data additionally requires an activated account.
- **Errors:** bad credentials → `401 invalid email or password` (identical for
  unknown email and wrong password, to avoid user enumeration); missing/anonymous →
  `401 not authenticated`; malformed/expired token → `401 invalid or missing
  authentication token`; valid token on a non-activated account → `403 account not activated`. The two
  classes are distinct on purpose: `401` = identity not proven, `403` = identity
  known but not allowed through.
- **Per-user scoping:** movements, income config, balance, reports and analytics
  only ever return the authenticated user's data. Categories are **shared**.
- **Note:** account activation gates the **financial routes**, not token issuance:
  a registered, non-activated user can still call `/tokens/authentication`, get a
  token, log out and change their password, but every financial route answers
  `403` until they follow the activation link.

## Categories

Shared catalog of spending/income categories used to classify movements.

| Method | Route | Description |
|---|---|---|
| GET | `/categories` | List categories |
| POST | `/categories` | Create a category |
| GET | `/categories/{id}` | Get a category |
| PUT | `/categories/{id}` | Update a category |
| DELETE | `/categories/{id}` | Delete a category |

## Movements (income `I` / expense `E`)

The single source of truth for financial data. Movements are normally recorded
by hand; `migrations/000004_add_mail_source.up.sql` added `mail_uid` /
`mail_message_id` back to the table so an ingested movement can record which
email it came from. Both are `NULL` for anything a user typed in, and both are
kept out of the JSON — see [Email ingestion](#email-ingestion).

| Method | Route | Description |
|---|---|---|
| POST | `/movements` | Create a movement |
| GET | `/movements` | Category nodes (each with its own figures) **+ incomes/expenses/balance across them** |
| GET | `/movements/expenses` | **Flat** list of expenses **+ the total** of the filter |
| GET | `/movements/summary` | Expense totals grouped by month |
| GET | `/movements/{id}` | Get a movement |
| PUT | `/movements/{id}` | Update a movement |
| DELETE | `/movements/{id}` | Delete a movement |

- **Filters** (list endpoints): `category_id`, `type` (`I`/`E`), `date_from`,
  `date_to`, `limit`. **`category_id` may repeat** to select several categories
  at once: `?category_id=3&category_id=2`.
- **`/movements`** returns `{ incomes, expenses, balance, groups }`: one node per
  selected category, each with the same three figures for its own movements,
  plus the sum across all of them. Income and expense are never added together —
  `balance` is `incomes - expenses`, as in `GET /balance`. With no `category_id`
  it is a single node labelled `all_categories` holding everything. See
  [API_MOVEMENTS_MULTI_CATEGORY.md](API_MOVEMENTS_MULTI_CATEGORY.md) — this
  replaced an earlier shape where `data` was a plain array of groups.
- **`/movements/expenses`** returns `{ total, movements }`: the total is the sum
  of the expenses matching the filter (all expenses when unfiltered), computed in
  memory from the returned list. It accepts several `category_id` too, but stays
  flat — no per-category breakdown.

## Email ingestion

Movements are normally entered by hand. This is the one path that creates them
without a human typing them in: it reads the bank's notification emails over
IMAP, parses each transaction and saves it as a movement.

| Method | Route | What it does |
|---|---|---|
| POST | `/ingestion/sync` | Full sync with the configured mailbox; returns `{processed, saved, errors, skipped, window, details}` |

- **Behind a feature flag that ships off** (`featureEnabled` in
  `internal/ingestion/service.go`). While off the route answers `201` with
  `{"message":"Not available"}` and contacts neither the mailbox nor the
  database. The value lives in the business layer on purpose, so enabling it
  takes a code change rather than an environment variable.
- **No authentication yet.** A `POST` that writes to the database and opens a
  connection to a real mailbox. Local use only until the auth phase lands.
- **Owner** comes from `INGESTION_USER_ID`, not from a session, for the same
  reason.
- **Deduplication** is per user: `(user_id, mail_uid, mail_message_id)`. An email
  already ingested is skipped — not re-saved, not an error. Re-running over the
  same mailbox saves nothing.
- **Category** is assigned from a merchant keyword (44 rules compiled into the
  binary), falling back to `INGESTION_CATEGORY_ID`.
- **Type** comes from the bank's verb: `Compraste`/`Pagaste`/`Transferiste`/
  `Retiraste` are expenses, `Recibiste` is income, and anything unrecognised
  defaults to income.

Full reference: [API_INGESTION.md](API_INGESTION.md).

## Fixed monthly income (config)

Versioned fixed income + billing cut day. Each entry is valid from its month
forward until a newer one exists, so past balances stay reproducible.

| Method | Route | Description |
|---|---|---|
| GET | `/incomes/config` | Current effective income config |
| PUT | `/incomes/config` | Create/update the income config (amount, cut day, month) |

## Balance

| Method | Route | Description |
|---|---|---|
| GET | `/balance` | Available balance for a date range (fixed income + incomes − expenses), with carry-over |
| GET | `/balance/periods` | Balance per billing period, with carry-over rolled forward and per-period deficit |

## Reports

| Method | Route | Description |
|---|---|---|
| GET | `/reports/export` | Export movements — `?format=json\|csv\|pdf`, `?months=` |

## Analytics

| Method | Route | Description |
|---|---|---|
| GET | `/analytics/summary` | Totals, monthly average, peak month, expense count |
| GET | `/analytics/by-category` | Spend per category with percentages |
| GET | `/analytics/trend` | Monthly spend trend |
| GET | `/analytics/top-expenses` | Largest expenses (`?limit=`) |
| GET | `/analytics/income-vs-expense` | Income vs expense per month + totals |

Common analytics filter: `?months=` (size of the trailing window).

## Operational

| Method | Route | Description |
|---|---|---|
| GET | `/health` | Liveness + DB ping (`{"status":"ok"}` / `degraded`) |

---

## Cross-cutting capabilities

- **Auth at the edge:** middlewares validate the bearer token (or, legacy, the
  session) and inject the user id into the request context; handlers read it from
  there, never from client input. The identity source is swappable (token/session/
  JWT) without touching the domain code.
- **Per-user data isolation:** every financial query is scoped by `user_id`.
- **Consistent responses:** all handlers use the `Envelope` helpers; errors map to
  proper HTTP status codes (`400`, `401`, `403`, `404`, `500`).
- **Manual entry, plus gated ingestion:** users record movements by hand. Email
  ingestion exists but ships disabled behind a feature flag, so in a default
  deployment manual entry is still the only path that creates a movement.
