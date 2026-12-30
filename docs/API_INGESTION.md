# Email ingestion

Reads the bank's notification emails from an IMAP mailbox, parses each
transaction and saves it as a `movement`. Duplicates are skipped and a category
is assigned from the merchant name.

Movements in this project are otherwise entered by hand. This is the one path
that creates them without a human typing them in.

> **This feature ships behind a flag that is off.** The endpoint answers
> `201` with `Not available` and touches nothing until it is enabled in
> code — see [Feature flag](#feature-flag--off-by-default).

Ported from the `myexpenses` project. The parsing is identical; what changed is
ownership, because this project has users and that one did not. See
[Differences from the source project](#differences-from-the-source-project).

---

## Feature flag — off by default

The whole feature is gated by a flag that **ships off**:

```go
// internal/ingestion/service.go
var featureEnabled = false
```

While it is off, `POST /api/v1/ingestion/sync` stays registered and answers,
but declines to do the work:

```http
HTTP/1.1 201 Created
Content-Type: application/json

{"message":"Not available"}
```

### What "off" actually means

The gate is the first statement in `Sync`, in the business layer, so off is a
real stop rather than a filter on the result:

| | Flag off | Flag on |
|---|---|---|
| Route registered | yes | yes |
| Mailbox contacted | **no** | yes |
| Movements written | **no** | yes |
| Duplicate checks run | **no** | yes |
| Typical response time | ~0.6 ms | ~2.5 s |

That last row is the easiest way to confirm the gate from outside: a gated call
returns before any network round trip to IMAP can happen.

### Why the value lives in the business layer

It is deliberately **not** read from the environment or from `Config`. Enabling
it takes a code change and a deploy, so it cannot be flipped by whoever edits
the deployment configuration or sets an environment variable.

That is the point while the endpoint has no authentication (see the warning
under [Endpoint](#endpoint)): the switch for a POST that
writes movements and opens a real mailbox belongs with the people who can read
this code, not with anyone who can reach the config.

The flag is **containment, not authentication**. It stops the feature from
being used; it does not stop the endpoint from being reached. Authentication is
still owed.

### Turning it on

Change the default to `true`, rebuild, deploy. `TestFeatureFlag_ShipsOff`
fails on purpose when the committed default is `true`, so flipping it for a
local experiment cannot be committed by accident.

For a one-off local run, prefer editing the value, rebuilding and reverting it,
rather than removing the test.

### On the 201

`201 Created` is what this endpoint was specified to return, so that a caller
can confirm the deployment is up. Note that nothing is created, and no
`Location` header is sent, so the status is not accurate in the HTTP sense —
`200 OK` would carry the same "service is alive" signal honestly, and `503` or
`501` would describe the state. The response is a one-line change in
`internal/ingestion/handler.go` if that is ever revisited; the test
`TestSync_AnswersNotAvailableWhileTheFeatureIsOff` pins the current contract.

---

## Endpoint

```
POST /api/v1/ingestion/sync
```

No body, no query parameters, **no authentication**. Triggers a full sync with
the configured mailbox.

> ### ⚠️ This endpoint is unauthenticated on purpose, for now
>
> It is a `POST` that writes to the database and opens a connection to a real
> mailbox, so anyone who can reach the port can trigger a full ingestion run.
> That is acceptable while it is only reachable from a local machine, and not
> acceptable anywhere else.
>
> The owner of the saved movements comes from `INGESTION_USER_ID`, not from a
> session, which is the other half of the same gap.
>
> `cmd/api/router.go` carries a `TODO` at the registration site, and the route
> protection matrix in `cmd/api/router_test.go` pins the endpoint as public. When
> the auth phase moves it into the activated-user group, that test fails until
> the line is moved too — the reminder is wired into the suite rather than left
> to memory.

### `200 OK`

```json
{
  "data": {
    "processed": 12,
    "saved": 9,
    "errors": 1,
    "skipped": 44,
    "window": "2026-12-28T06:00:00-05:00",
    "details": [
      "uid=4821: no recognizable transaction found in body: ..."
    ]
  }
}
```

| Field | Meaning |
|---|---|
| `processed` | New candidates found — emails already ingested, and those outside the window, are discounted |
| `saved` | Movements actually written in this run |
| `errors` | Emails that could not be processed (parse failure or database error) |
| `skipped` | Emails the server returned that fell before the window. Omitted when zero |
| `window` | The lower bound this run applied. Omitted when no window is configured |
| `details` | One message per failing email UID. Omitted entirely when there are none |

`window` exists so a `saved: 0` can be read: it tells "nothing new arrived" apart
from "the run swept the wrong day".

### `500 Internal Server Error`

```json
{ "error": "internal server error" }
```

Only 200 or 500 are possible. Every failure — invalid IMAP credentials, a
missing mailbox — collapses into a generic 500 that logs the real cause
server-side and tells the client nothing. A single email that fails does **not**
abort the run: it adds to `errors` and the loop moves on.

---

## Deduplication

Two barriers, in this order:

1. **In code.** `IsAlreadyCreated` is consulted before every insert. A match logs
   a skip, decrements `processed` and continues — no error, no second movement.
2. **In the database.** `UNIQUE KEY uq_mail_source (user_id, mail_uid, mail_message_id)`.

### Why the key carries the user

A `mail_uid` is an IMAP UID, which is assigned **per mailbox**. Message number 1
of one inbox and message number 1 of another are both UID 1. Keying on
`(mail_uid, mail_message_id)` alone — which is what the source project does —
would let a second user's mailbox collide with the first's, and the ingestion
would skip their messages as already processed. That loses movements silently,
with a `200 OK` and `saved: 0`, which is the worst way for this to fail.

Scoping the key to the owner gives each mailbox its own namespace.

### What this does and does not protect against

| Case | Result |
|---|---|
| Running the sync twice over the same mailbox | Nothing is saved the second time |
| Two users whose mailboxes share an IMAP UID | Both are ingested, correctly |
| A movement entered by hand | Both mail columns are NULL; never collides with anything |
| **The bank sending the same transaction as two different emails** | **Two movements** |

The last row is a real limitation: deduplication is by *email identity*, not by
*transaction identity*. The source project has the same behaviour. Catching it
would mean matching on amount + date + merchant, which risks discarding genuine
repeat purchases — a design decision for a later iteration, not a fix.

### NULLs

MySQL does not enforce uniqueness across rows whose key columns are NULL, so
every hand-entered movement — which is all of them before this feature — keeps
both columns NULL and never collides. Migration `000004` only adds columns; it
rewrites no existing row.

---

## Configuration

| Variable | Default | For what |
|---|---|---|
| `IMAP_HOST` | `imap.gmail.com` | IMAP server |
| `IMAP_PORT` | `993` | IMAP port (TLS) |
| `IMAP_USER` | *(empty)* | Mailbox account |
| `IMAP_PASSWORD` | *(empty)* | **Gmail App Password**, not the account password |
| `INGESTION_FROM` | *(empty — **required**)* | Accepted senders, comma separated. With none set, `Sync` returns `ErrNoSenderConfigured` rather than reading the mailbox |
| `INGESTION_MAILBOX` | `INBOX` | IMAP folder to read |
| `INGESTION_LIMIT` | `3000` | Ceiling on emails per run |
| `INGESTION_CATEGORY_ID` | `10` | Fallback category when no rule matches ("Otros gastos") |
| `INGESTION_USER_ID` | `2` | Owner of the saved movements, and the scope of the dedup check |
| `INGESTION_SINCE_TIME` | *(empty)* | `HH:MM` — narrows a run to messages from that time of day onward, today. Empty sweeps the whole mailbox |
| `INGESTION_TIMEZONE` | `America/Bogota` | The zone `INGESTION_SINCE_TIME` is read in |

A malformed or non-positive `INGESTION_LIMIT`, `INGESTION_CATEGORY_ID` or
`INGESTION_USER_ID` falls back to its default rather than becoming zero — a zero
limit would fetch nothing and user 0 would save movements to nobody.

`IMAP_PASSWORD` is a real credential. It belongs in `.env` (gitignored) and is
substituted into `docker-compose.yml` as `${IMAP_PASSWORD}`, the same pattern the
SMTP credentials already use. **Never write it into a tracked file.**

### The sender filter matches substrings

The IMAP `HEADER From` criterion compares **substrings**, not whole addresses.
That is why `INGESTION_FROM` holds *domains*: `notifications.example.com`
covers `an.notifications.example.com`, `ayn.notifications.example.com` and any
subdomain the sender adopts later.

It is also why an **empty** list is refused instead of defaulted. An empty
substring matches every message, so a blank `INGESTION_FROM` would turn the
filter into "read the whole mailbox".

This matters. In October 2026 the bank moved its alerts from the `an.` subdomain
to `ayn.`. The filter named a full address, the `SEARCH` stopped matching, and
the ingestion froze for two weeks while returning `200 OK` with `saved: 0`. A
sustained `saved: 0` does not mean "nothing new".

When several senders are configured, one `SEARCH` runs per sender and the
results are merged (OR).

---

## How a run works

```
IMAP mailbox
    │
    ▼
mail.Client.ListMessages()     filters by sender and count — no date window
    │
    ▼
ParseTransactionBody()         eight regex patterns; amount, merchant, date, hour
    │
    ▼
IsAlreadyCreated()             skip if this user already ingested this email
    │
    ▼
CategoryResolver.Resolve()     category from a merchant keyword
    │
    ▼
resolveMovementType()          "E" (expense) or "I" (income), from the verb
    │
    ▼
movement.Repository.Create()   insert, owned by INGESTION_USER_ID
```

### At startup

`initIngestion` reads **every** category once and builds the resolver's name→id
map. The map is never refreshed, so **a category added to the database later is
only picked up after a restart**.

Failing to read the categories aborts startup. The alternative — booting with an
empty map — would send every ingested movement to the fallback category without
saying so.

### The time window

`INGESTION_SINCE_TIME=06:00` limits a run to what arrived from six in the
morning onward, on the day the run happens. It follows the calendar rather than
the moment the process booted, so running it tomorrow means tomorrow from six.

It is enforced in two places, because neither alone is enough:

1. **At the server.** `DateFrom` becomes an IMAP `SEARCH SINCE`, so the mailbox
   is narrowed before anything is downloaded. But `SINCE` has **day
   granularity** — it cannot express a time of day.
2. **Per message.** Anything the server returned from earlier in the day is
   dropped by comparing the **envelope `Date`**, which carries a timezone, rather
   than the time written in the body, which does not.

A dropped message counts in `skipped`, comes off `processed`, and is **not** an
error.

> #### The timezone is not cosmetic
>
> The container runs in UTC; the bank, the movements and the person reading them
> are in Colombia. Read in container time, `06:00` would mean 01:00 local — and
> any evening after 19:00 local, UTC is already on the next date, so "today"
> would resolve to the wrong day entirely and the run would find nothing.
>
> `INGESTION_TIMEZONE` defaults to `America/Bogota` for that reason. The image
> installs `tzdata` (`Dockerfile:17`) so the zone resolves; if it ever cannot,
> the code falls back to UTC and logs that it did, rather than silently sweeping
> the wrong window.
>
> A message with no envelope `Date` cannot be placed in time, so it is kept
> rather than dropped — losing a real movement over missing metadata would be
> worse than ingesting one message early.

### Movement type

`resolveMovementType` reads the verb that `mail.ParseTransactionType` extracted:

| Verb | Type |
|---|---|
| `Compraste`, `Pagaste`, `Transferiste`, `Retiraste` | Expense (`E`) |
| `Recibiste` | Income (`I`) |
| Anything else | Income (`I`) |

**The fallback is income, and that is a trap worth knowing about.** The regex
requires *some* issuer prefix before the verb — any word followed by a colon,
not a particular institution. If the sender changes its template so the verb no
longer follows a prefix, the verb stops matching, `ParseTransactionType` returns
`No Especificada`, and purchases start being booked as **income** — silently,
with no error. A template change should fail loudly instead; it does not.
`TestResolveMovementType` pins the current behaviour so a change to it is at
least deliberate.

### Category

`Resolve` takes the first rule whose keyword appears in the merchant name
(case-insensitive). Rules are sorted **longest keyword first**, so the specific
beats the generic: `CARULLCL140` → *Retiro* is evaluated before `CARULLA` →
*Alimentacion*. No match, or a rule naming a category the database does not have,
falls back to `INGESTION_CATEGORY_ID`.

The 44 rules live in `internal/ingestion/categorias.json` and are **compiled into
the binary** with `//go:embed`. Changing them means editing that file and
rebuilding. `ParseRulesFile` exists for loading them from disk but nothing wires
it up.

`TestDefaultRules_EveryCategoryExistsInTheSeededSet` fails if a rule names a
category no migration seeds, so a rule cannot quietly become dead weight.

### What is stored

| Column | Source |
|---|---|
| `user_id` | `INGESTION_USER_ID` |
| `category_id` | `CategoryResolver.Resolve()`, or the fallback |
| `type` | `resolveMovementType()` → `E` / `I` |
| `amount` | Parsed from the body |
| `description` | The merchant or counterparty |
| `date` | **The date written in the email body**, not the header's |
| `hour` | The body's time, normalised to `HH:MM:SS` |
| `mail_uid`, `mail_message_id` | IMAP identifiers, for deduplication |

Dates carry **no timezone**: the local time the bank wrote in the body is taken
at face value, and the header `Date` (which does carry an offset) is ignored.

The transaction verb is **not persisted**. There is no column for it; it lives
only long enough to decide `E` or `I`.

---

## Amount formats

`parseAmount` decides which separator is the decimal by **which one comes last**:

| Input | Reading | Result |
|---|---|---|
| `16.000,00` | Colombian: dot = thousands, comma = decimal | `16000.00` |
| `3,221,000.00` | US/PSE: comma = thousands, dot = decimal | `3221000.00` |
| `650,000` | Comma = thousands, no decimals | `650000.00` |
| `100.00` | Plain decimal | `100.00` |

## Body patterns

| Pattern | Shape | Case |
|---|---|---|
| A | `Compraste $X en DESC con tu T.Deb *1234, el DD/MM/AAAA a las HH:MM` | Card purchase |
| B | `Compraste $X en DESC, el HH:MM a las DD/MM/AAAA` | Digital services (time before date) |
| C | `Pagaste $X en DESC con tu T.Cred *1234, el DD/MM/AAAA a las HH:MM` | Credit card payment |
| D | `Tranferiste $X en DESC, el HH:MM a las DD/MM/AAAA` | Transfer (with the bank's own typo) |
| E | `Recibiste una transferencia por $X de DESC en tu cuenta **1234, el ...` | Incoming transfer |
| F | `Retiraste $X en DESC de tu T.Deb **1234 el DD/MM/AAAA a las HH:MM` | ATM withdrawal |
| G | `Pagaste $X a DESC desde tu producto *1234 el DD/MM/AAAA HH:MM:SS` | PSE/ACH payment |
| H | `Transferiste $X desde tu cuenta *1234 a la cuenta *5678 el ...` | Account-to-account |

They are tried in order; the first match wins. No match means the email adds to
`errors` and appears in `details`.

---

## Running it

### 1. Configure

```bash
cp .env.example .env
```

Fill in `IMAP_USER` and `IMAP_PASSWORD`. For Gmail the password must be an
**App Password**: Google Account → Security → 2-Step Verification → App
passwords.

### 2. Apply the migration

The schema is managed by golang-migrate and is **not** auto-loaded. From the
repo root, with the stack running:

```bash
NET=mybasics-expenses_mybasics_expenses_net
DSN="mysql://mybasics_user:secret@tcp(db:3306)/mybasics_expenses?multiStatements=true"
docker run --rm --network "$NET" -v "$(pwd)/migrations:/migrations" migrate/migrate \
  -path=/migrations -database "$DSN" up
```

This is data-safe: `000004` only adds columns and never touches the volume.

### 3. Start the API

```bash
docker compose up --build -d      # rebuilds the image and keeps the data
```

Changing a variable in `.env` requires **recreating** the container
(`docker compose up -d api`); restarting it does not reload the environment.
Changing code or `categorias.json` also requires `--build`.

### 4. Trigger a sync

```bash
curl -X POST http://localhost:8082/api/v1/ingestion/sync
```

A run over a mailbox with years of history takes around 45 seconds and downloads
thousands of full emails. The server's `WriteTimeout` is 10 minutes for exactly
this reason (`cmd/api/main.go:40`).

### 5. Check what landed

```bash
curl http://localhost:8082/api/v1/movements \
  -H "Authorization: Bearer $TOKEN" | jq '.data'
```

---

## Behaviours worth knowing

1. **`errors` mixes unrelated causes.** A promotional email from the bank that is
   not a transaction counts the same as a database failure. A healthy run over a
   long mailbox history can therefore report hundreds of `errors` — they are the
   non-transactional emails from the same sender.

2. **Without `INGESTION_SINCE_TIME`, there is no date window.** Every run
   re-downloads and re-parses the whole history the sender filter matches,
   bounded only by `INGESTION_LIMIT`. Setting the variable narrows both the
   fetch and what gets saved; leaving it empty keeps the original behaviour.

3. **The limit trims the oldest.** It applies to the merged results of all
   senders and keeps the newest. A history larger than `INGESTION_LIMIT` loses
   its oldest entries from that run.

4. **The category map is read once at startup**, so new categories need a
   restart.

5. **A sustained `saved: 0` is not proof that nothing is new** — see the sender
   filter section.

---

## Differences from the source project

Everything below is the full list of what changed when porting from
`myexpenses`. The parsing, patterns, amount handling, rules and type mapping are
untouched.

| Aspect | `myexpenses` | Here |
|---|---|---|
| Owner of saved movements | No concept of one (single-user) | `INGESTION_USER_ID`, default 2 |
| Unique key | `(mail_uid, mail_message_id)` | `(user_id, mail_uid, mail_message_id)` |
| `IsAlreadyCreated` | `(ctx, uid, messageID)` | `(ctx, userID, uid, messageID)` |
| `Create` | `(ctx, movement)` | `(ctx, userID, movement)` |
| Mail fields in JSON | Serialised | `json:"-"` — storage only |
| `Movement.TransactionType` | Field exists, never persisted | Field dropped; the verb stays local to the service |
| Three rule categories | `Impuestos vivienda`, `Other`, `Seguro carro` | `Impuestos`, `Otros gastos`, `Otros gastos` |
| Credential handling | App Password committed in compose and `.env.example` | `.env` only, substituted into compose |
| `service.Sync` tests | None | Covered, including idempotency and cross-user UIDs |

On the renamed rules: `Other` and `Seguro carro` did not exist as categories in
the source project either, so they were already falling through to the default.
Naming `Otros gastos` explicitly preserves the behaviour and drops the pretence.
`Impuestos vivienda` is this project's `Impuestos` — the same category under a
different name.

---

## Code locations

| File | Role |
|---|---|
| `internal/ingestion/handler.go` | Registers `POST /ingestion/sync`, calls the service |
| `internal/ingestion/service.go` | Orchestration: fetch, parse, dedup, classify, save. Holds `Config` and `SyncResult` |
| `internal/ingestion/parser.go` | The eight patterns and `parseAmount` |
| `internal/ingestion/category_resolver.go` | Keyword → category, rules embedded with `//go:embed` |
| `internal/ingestion/categorias.json` | The 44 rules, compiled into the binary |
| `internal/mail/client.go` | IMAP client: dial with retries, SEARCH, FETCH, MIME/HTML extraction |
| `internal/mail/parser.go` | `ParseTransactionType` — extracts the verb |
| `internal/movement/repository.go` | `Create` and `IsAlreadyCreated` |
| `migrations/000004_add_mail_source.up.sql` | The two columns and the unique key |
| `cmd/api/app.go` | `ingestionConfig`, `categoryIDsByName`, `initIngestion` |
| `cmd/api/router.go` | Route registration, with the security `TODO` |

## Not in this phase

- Authentication on the endpoint, and taking the owner from the session instead
  of from configuration.
- An upper bound on the window (`DateTo`), and windows spanning more than the
  current day. `mail.Filter` supports both; only the lower bound is wired.
- Separating "not a transaction" from "failed to save" in the `errors` count.
- Deduplicating by transaction rather than by email.

## Related

- [ARCHITECTURE.md](ARCHITECTURE.md) — the layered pattern this follows
- [../DOCKER.md](../DOCKER.md) — Compose services, ports and variables
- `GET /api/v1/movements` — the listing these movements show up in, documented
  in [../README.md](../README.md)
