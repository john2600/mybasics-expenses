# Configuration audit — what is hardcoded today

> **Status:** Analysis only · **Date:** 2026-09 · **Scope:** everything that
> pins this project to `localhost`
>
> This is an inventory, not a change. No code was modified. The purpose is to
> feed a task backlog: each row below is a candidate for becoming
> configuration before the app runs anywhere other than a developer's laptop.
>
> **How the values get read is deliberately out of scope.** Whether that ends
> up being plain `os.Getenv`, a config struct, a library, or files mounted by
> the orchestrator is a separate decision. What this document fixes is *the
> list*.

**Reading the tables**

| Mark | Meaning |
|---|---|
| 🔴 | Breaks or misbehaves the moment the app is not on localhost |
| 🟠 | Works, but has to differ between dev / staging / prod |
| 🟡 | Operational tuning — worth externalising, no urgency |
| ⚪ | Listed for completeness; **probably should stay in code** |

---

## A. Already driven by the environment

The baseline. These are read through `getEnv(key, fallback)` in
`cmd/api/app.go`, and are the pattern the rest would follow.

| Variable | Default | Read at |
|---|---|---|
| `PORT` | `8080` | `cmd/api/main.go:37` |
| `DB_HOST` | `localhost` | `cmd/api/app.go:102` |
| `DB_PORT` | `3306` | `app.go:103` |
| `DB_USER` | `root` | `app.go:104` |
| `DB_PASSWORD` | *(empty)* | `app.go:105` |
| `DB_NAME` | `mybasics_expenses` | `app.go:106` |
| `SMTP_HOST` | `sandbox.smtp.mailtrap.io` | `app.go:126` |
| `SMTP_PORT` | `587` | `app.go:119` |
| `SMTP_USERNAME` | *(empty)* | `app.go:128` |
| `SMTP_PASSWORD` | *(empty)* | `app.go:129` |
| `SMTP_FROM` | `MyBasics-Expenses <no-reply@example.com>` | `app.go:130` |

Compose-only (substituted into `docker-compose.yml`, never read by the app):
`DB_HOST_PORT` (default 3308), `API_HOST_PORT` (default 8081).

---

## B. Hardcoded in Go — breaks off localhost

| # | Value | Where | Why it breaks | Candidate |
|---|---|---|---|---|
| 🔴 B1 | `"http://localhost:8081"` | `internal/users/welcome.go:28` | Every welcome email carries an activation link pointing at the recipient's own machine. Combined with the activation guard, a registered user gets 403 on every financial route with **no way to recover**. | `ACTIVATION_BASE_URL` |
| 🔴 B2 | `Access-Control-Allow-Origin: *` | `cmd/api/router.go:86` | Valid for a bearer-token API, but a real frontend origin has to be pinned per environment. `Allow-Methods` and `Allow-Headers` are fixed alongside it. | `CORS_ALLOWED_ORIGINS` |

B1 already carries its own `TODO` in the source. It is the single item on this
page that makes a remote deployment unusable rather than merely awkward.

---

## C. Hardcoded in Go — operational tuning

Correct on a laptop, wrong sooner or later anywhere else.

| # | Value | Where | Note | Candidate |
|---|---|---|---|---|
| 🟠 C1 | `WriteTimeout: 10 * time.Minute` | `main.go:40` | Long, presumably for PDF export. **Any reverse proxy in front needs a matching timeout** (nginx defaults to 60s) or long exports get cut by the proxy. | `HTTP_WRITE_TIMEOUT` |
| 🟡 C2 | `ReadTimeout: 15s`, `IdleTimeout: 60s` | `main.go:39,41` | | `HTTP_READ_TIMEOUT`, `HTTP_IDLE_TIMEOUT` |
| 🟡 C3 | shutdown grace `10 * time.Second` | `main.go:53` | Must fit inside the orchestrator's own termination grace period. | `SHUTDOWN_TIMEOUT` |
| 🟠 C4 | `MaxOpenConns(25)`, `MaxIdleConns(10)`, `ConnMaxLifetime(5m)` | `platform/database/mysql.go:31-33` | 25 × N instances can exhaust a managed database's connection limit. Needs to scale with replica count. | `DB_MAX_OPEN_CONNS`, `DB_MAX_IDLE_CONNS`, `DB_CONN_MAX_LIFETIME` |
| 🟠 C5 | DSN options `parseTime=true&charset=utf8mb4&collation=utf8mb4_unicode_ci` | `mysql.go:22` | No `loc=` and **no TLS parameter**. A managed database usually requires TLS in transit — the DSN has no way to ask for it today. | `DB_TLS_MODE`, `DB_TIMEZONE` |
| 🟠 C6 | session `Lifetime = 12 * time.Hour` | `app.go:142` | | `SESSION_LIFETIME` |
| 🟠 C7 | auth token TTL `24 * time.Hour` | `security/token_service.go:93` | | `AUTH_TOKEN_TTL` |
| 🟠 C8 | activation token TTL `3 * 24 * time.Hour` | `users/service.go:54` | | `ACTIVATION_TOKEN_TTL` |
| 🟡 C9 | health-check ping timeout `3s` | `router.go:74` | | `HEALTH_TIMEOUT` |
| 🟡 C10 | token query timeout `dbTimeout = 3s` | `security/token_repository.go:15` | On every authenticated request. | `DB_QUERY_TIMEOUT` |
| 🟡 C11 | welcome-email goroutine timeout `30s` | `users/service.go:63` | | — |
| 🟡 C12 | mailer `maxAttempts = 3`, backoff `500ms` | `mailer/mailer.go:70,83` | | `SMTP_MAX_ATTEMPTS` |
| 🟡 C13 | `welcomeSubject` | `users/welcome.go:24` | Also: the template is embedded at build time, so copy changes need a rebuild. Acceptable, worth knowing. | — |
| 🟠 C14 | `bcryptCost = 12` | `users/model.go:17` | Borderline: a security parameter, but one you may want to raise as hardware improves without editing code. | `BCRYPT_COST` |

---

## D. Domain rules — listed, but keep them in code

Flagged so nobody externalises them mechanically. These are product decisions,
not deployment concerns; making them environment-dependent would mean the same
API behaves differently per environment, which is worse than hardcoding.

| Value | Where |
|---|---|
| ⚪ `months` default 3, range 1–12 | `analytics/handler.go:113-116`, `reports/handler.go:36-39` |
| ⚪ top-expenses `limit` default 10, max 50 | `analytics/handler.go:77-80` |
| ⚪ `cut_day` range 1–28, default 24 | `incomes/service.go:32`, `incomes/repository.go:49` |
| ⚪ `maxPasswordBytes = 72` | `users/model.go:135`, `data/user.go:16` (**duplicated constant**) |
| ⚪ `mysqlErrDuplicateEntry = 1062` | `users/repository.go:15` |
| ⚪ default income description `"Ingreso fijo"` | `incomes/repository.go:50` — the last Spanish string in the codebase, and it reaches the API response |

---

## E. Docker Compose

| # | Value | Line | Note | Candidate |
|---|---|---|---|---|
| 🔴 E1 | `MYSQL_ROOT_PASSWORD: rootsecret` | 10 | Committed. Also **duplicated** inside the healthcheck command (line 26) as `-prootsecret`, so rotating it means editing two places. | secret store |
| 🔴 E2 | `MYSQL_PASSWORD: secret` / `DB_PASSWORD: secret` | 13, 46 | Committed, and the same value written twice. | secret store |
| 🟠 E3 | `MYSQL_DATABASE`/`DB_NAME`, `MYSQL_USER`/`DB_USER` | 11-12, 45, 47 | Each declared twice — the db service and the api service must agree by hand. | `DB_NAME`, `DB_USER` |
| 🟠 E4 | `PORT: 8081` | 42 | See open question Q1 — this conflicts with two other places. | — |
| 🟠 E5 | `build: .` | 35 | A cloud deploy pulls a prebuilt image from a registry rather than building on the host. | `API_IMAGE` |
| 🟠 E6 | `container_name:` on both services | 7, 36 | Fixed names prevent running more than one replica, and most orchestrators assign their own. | remove |
| 🟡 E7 | `image: mysql:8.0` | 6 | Floating minor tag: a rebuild can pick up a different 8.0.x. | `MYSQL_IMAGE` |
| 🟡 E8 | healthcheck `interval 10s / timeout 5s / retries 5` | 27-29 | | — |
| 🟡 E9 | network `mybasics_expenses_net`, volume `db_data` | 31, 68 | Fine locally; in the cloud the volume becomes a managed disk or disappears entirely with a managed database. | — |
| 🟡 E10 | `restart: unless-stopped` | 8, 37 | A compose-level concern; orchestrators handle restarts themselves. | — |

**Missing rather than hardcoded:** the `api` service has **no healthcheck**,
although `/health` exists and already reports 503 when the database is
unreachable. Any orchestrator will want it.

---

## F. Dockerfile

| # | Value | Line | Note |
|---|---|---|---|
| 🟠 F1 | `EXPOSE 8080` | 23 | See Q1 — disagrees with compose. |
| 🟡 F2 | `FROM golang:1.25-alpine`, `FROM alpine:3.19` | 2, 15 | Floating tags; a rebuild months later is not reproducible. Pin by digest for releases. |
| 🟡 F3 | No `USER` directive | — | The container runs as root. Two lines to fix. |
| 🟡 F4 | `tzdata` installed but `TZ` never set | 17 | See Q5. |

---

## G. Documentation and operator commands

Not runtime configuration, but they encode the same localhost assumptions and
will mislead whoever runs the first cloud deploy.

- `CLAUDE.md:96` and `README.md:257` hardcode the compose network name
  `mybasics-expenses_mybasics_expenses_net` in the `migrate` command. That name
  is derived from the project directory name, so it is wrong on any host where
  the checkout lives elsewhere.
- `README.md` mixes `localhost:8080` (local run) and `localhost:8081` (compose)
  across its examples; `DOCKER.md` uses `localhost:8081` and port `3308`.
- **How migrations run is not defined for a deployment at all.** Today it is a
  manual `docker run --rm --network ... migrate/migrate ... up`. In a cloud
  environment this has to become part of the deploy, or the first boot finds an
  empty schema.

---

## Audit findings

Things this sweep turned up that are not simply "a value in the wrong place".

**1. Three different opinions about the API port.** The app defaults to `8080`
(`main.go:37`), the Dockerfile exposes `8080`, and compose sets `PORT: 8081`
and publishes `8081`. They happen not to collide because compose overrides the
app, and `EXPOSE` is documentation only. Still, nothing states which is
canonical.

**2. `.env` has two consumers with different needs.** Compose reads it for
variable substitution (`DB_HOST_PORT`, `API_HOST_PORT`, `SMTP_*`), and the app
reads it again through `godotenv.Load()` in `run()`. So the same file serves
host-level and process-level configuration. Whatever the future config
mechanism is, it has to keep working for both — or the two have to be split.

**3. Timezone handling is inconsistent, and moving host changes behaviour.**
`internal/balance/service.go:64,103` uses `time.Now()` — the server's local
time — while `incomes`, `analytics` and `reports` all use `time.Now().UTC()`.
The DSN sets `parseTime=true` with no `loc=`, so the driver parses `DATETIME`
as UTC. The container has `tzdata` but no `TZ`, so it runs UTC. On a laptop at
UTC-5 the balance module and everything else disagree about what "today" is;
in the cloud they agree, silently changing which billing period a movement near
the cut day falls into. **This is a behaviour change caused purely by moving
host, which is exactly what this audit is looking for.**

**4. The DSN cannot request TLS.** `mysql.go:22` builds a fixed option string
with no `tls=` parameter. Managed MySQL (RDS, Cloud SQL, PlanetScale) commonly
requires or strongly prefers TLS in transit. This is a code change, not just a
variable.

**5. Secrets are duplicated, so rotation is error-prone.** The root password
appears twice in compose (env + healthcheck), the app password twice (db
service + api service). Any rotation that misses one leaves the stack broken in
a way that only shows up on the next restart.

**6. `.env.example` is complete for the app but silent about compose.**
`DB_HOST_PORT`/`API_HOST_PORT` are documented there as commented-out lines,
which is right; worth keeping that in mind so a future config refactor does not
drop them.

---

## Open questions

Each of these changes what the task looks like, so they are worth answering
before the work is scoped.

**Q1 — Which port is canonical?** Should the app default to 8080 and the
deployment override it, or should everything standardise on one number? The
answer decides whether `EXPOSE` and the compose `PORT` are fixed or removed.

**Q2 — Is the database a container or a managed service in dev/staging?** If
managed, the `db` compose service disappears along with `MYSQL_*`, the volume
and the healthcheck, and `DB_TLS_MODE` (finding 4) becomes mandatory rather
than optional.

**Q3 — What is the activation link actually pointing at?** Today it is the API
itself. If a web frontend ever exists, the link should probably open the
frontend, which then calls the API. That makes B1 not just "read a variable"
but a decision about who owns the activation page. Related: if TLS terminates
at a proxy, the value must be `https://` and the app must not try to infer it
from the request.

**Q4 — One variable per setting, or grouped?** This audit lists ~25 candidates.
Whether that becomes 25 flat variables or a smaller set of structured values is
the implementation decision explicitly deferred — but the count is the input to
making it.

**Q5 — What timezone should the service run in?** Setting `TZ=UTC` explicitly
and making finding 3 consistent is cheap now. It gets expensive once users have
data spanning a change.

**Q6 — Where do secrets come from in the target cloud?** The answer (platform
secret manager, mounted files, injected env) determines whether the secret
items above become environment variables at all, or something else entirely.

---

## Suggested task breakdown

Grouped so each is independently shippable.

1. **Make the activation URL configurable** — B1 alone. Smallest possible
   change, and the only one that currently makes a remote deployment unusable.
   Blocked on Q3.
2. **Externalise CORS origins** — B2.
3. **Externalise the HTTP and database timeouts and pool settings** — C1–C5,
   C9, C10. Natural single task; C1 must be decided together with whatever
   proxy sits in front.
4. **Externalise token and session lifetimes** — C6, C7, C8.
5. **Remove duplicated infrastructure values from compose** — E1–E3, plus the
   `api` healthcheck that is missing. Do this together with the secret rotation
   already pending in `docs/PROD_READINESS.md`.
6. **Make the deployment image and migrations explicit** — E5, E6, and the
   undefined migration step from section G.
7. **Fix the timezone inconsistency** — finding 3. Small, and it is a latent
   correctness bug rather than a configuration item.
8. **Add TLS support to the DSN** — finding 4. Code change; gated on Q2.
9. **Update the docs that hardcode localhost and the compose network name** —
   section G.

## Related

- `docs/PROD_READINESS.md` — deployment blockers and accepted risks.
- `docs/ADR-003-tls-termination.md` — where TLS terminates, which feeds Q3 and C1.
- `docs/ADR-002-reports-service.md` — the asynchronous-report design that would
  remove the 10-minute `WriteTimeout` pressure entirely.
