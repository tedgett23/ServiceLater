# ServiceLater

A fast, modern ITSM platform. See [docs/](docs/README.md) for the design notes and [docs/apps-platform.md](docs/apps-platform.md) for the platform's architecture.

| Path | Contents |
|---|---|
| `backend/` | Go API (Chi, pgx, sqlc, goose migrations in `backend/db/migrations`) |
| `web/` | SvelteKit SPA (built with adapter-static, embedded in the Go binary) |
| `apps/` | First-party apps (incident, change, CMDB, knowledge, catalog) in the §11 app format. See [docs/apps-platform.md](docs/apps-platform.md) |
| `deploy/` | Docker Compose (AIO and split) |
| `docs/` | Design notes and decisions |

## Installing

[docs/install.md](docs/install.md) walks through a new installation from the published image
(`ghcr.io/tedgett23/servicelater`) with Docker Compose, from an empty machine to an instance ready for people. Other
ways to deploy are in [docs/deploy.md](docs/deploy.md).

## Dev

    make dev-db        # Postgres (skip if you already have one)
    make dev-backend   # :8080; installs the first-party apps at startup
    make dev-web
    make sync-apps     # optional: reapply the bundled apps and apps-local/ without restarting the backend
    make check         # lint + tests

## Running modes

One binary, one image. `SL_ROLES` selects what a process does (`web`, `api`, `worker`, or `all`, the default):

- **AIO:** `SL_ROLES=all` serves UI, API and background workers in one process.
- **Split:** run separate `web`, `api` and `worker` processes and scale each independently (`deploy/compose/docker-compose.split.yml`).

Two settings tune capacity: `SL_WORKER_CONCURRENCY` (background jobs and workflow steps run at once, default 4; about 8 is the sweet spot on a dedicated worker, see `docs/apps-platform.md` §7.6) Rate limits (API requests per person and per key, sign-in attempts, webhooks, SQL queries, SMS codes and live connections) are set under Admin → Rate limits; `SL_MAX_LIVE_CONNS` is no longer read.

TLS is off by default (terminate at a load balancer or ingress). `SL_TLS=auto` uses Let's Encrypt; `SL_TLS=files` uses your certificate.

## Database

Postgres 17. The migrating DB user needs `CREATEROLE` (migration `00001` creates the `servicelater_app` role that RLS applies to; the Compose `POSTGRES_USER` is a superuser and already qualifies). Go tests truncate a scratch database, `servicelater_test` by default (`make test`); an override in `SL_TEST_DATABASE_URL` must name a database ending in `_test`. The migration test also creates a throwaway database per run, so the role needs `CREATEDB` too (`ALTER ROLE servicelater CREATEDB`); it skips itself without it.

## Auth

Password login (bcrypt) issues two httpOnly, SameSite=Strict cookies: a 15-minute JWT access token and a 30-day rotating refresh token (stored hashed in the unlogged `sessions` table; replaying a rotated token revokes the whole session family). `SL_JWT_SECRET` is required for the `api` role. Set `SL_BOOTSTRAP_ADMIN_EMAIL` and `SL_BOOTSTRAP_ADMIN_PASSWORD` to create the first admin on an empty database. `make dev-backend` sets dev values (`admin@localhost` / `admin-password`).

Secrets such as the mail server password are encrypted with `SL_SECRETS_KEY` (or the file in `SL_SECRETS_KEY_FILE`), which is never stored in the database; generate one with `servicelater secrets gen-key` and give every `api` and `worker` server the same key. Email is set up in Admin → Email.

Endpoints: `POST /api/v1/auth/login`, `/refresh`, `/logout`, `GET /api/v1/auth/me`. Logins are limited to 10 attempts per 15 minutes per client IP and email.

## API

The reference is generated from the Go source, never written by hand: every running server serves it at `/docs/api` (readable without signing in) and as OpenAPI 3.2 at `/api/v1/openapi.json`. The generator (`internal/openapi`, run with `make openapi`) reads the routes, the roles they require, each handler's doc comment, and the request and response types; `make test` fails if the committed document is out of date or misses a route the router serves.

Everything is under `/api/v1`, cookie-authenticated, and scoped by Postgres RLS (end users see only their own tickets; agents and admins see all). A record you may not see answers 404, like one that does not exist.

Status flow: `new` to `in_progress`, `on_hold`, `resolved` or `closed`; `in_progress` and `on_hold` to `resolved`; `resolved` to `in_progress` (reopen) or `closed`.

Tickets have a `type` (`incident`, `change` ...) and a `reference` (`INC42`): numbers count within a type. Ticket and comment responses include display names (`requester_name`, `assignee_name`, `assignment_group_name`, `author_name`), so clients never need a user lookup.

Groups are teams: a ticket's `assignment_group_id` routes it to one, and its assignee must be a member. Admins manage them in the UI (Admin, then Groups), through the API, or with `servicelater group list|create|members|add|remove`.

People are notified in the app (the bell) when a ticket is assigned to them, and a team when a ticket lands in its queue with nobody on it. Both are ordinary app content in `core-itsm` (a rule plus a template in `notifications/`), so their wording and who hears about what can be changed in a local layer; see `docs/apps-platform.md` §6.5.

What someone may do comes from permissions. Everyone has a base role (admin, agent or end user), and admins can grant more roles to people or to whole groups under Admin, then Roles. Roles come from apps (`roles/` in an app; `core-itsm` ships Ticket viewer and Group manager, `change-management` Change manager and CAB member). Each installed app also acts as an identity of its own, with exactly the permissions its manifest declares, which must be approved when it is installed (`servicelater app install -approve-permissions`): its async rules and workflows run with them, on behalf of the person who set them off.

Admins also manage people under Admin, then Users: add someone with a password, change their name, email or role, reset a password, add them to groups, and deactivate them. A deactivated person cannot sign in, is signed out everywhere, and is no longer offered as an assignee or asked to approve; their tickets and comments keep their name. Only someone with no history can be deleted. There is always at least one active admin, and an admin cannot demote, deactivate or delete themselves.

## UI

A SvelteKit SPA: sign-in page, then a master-detail ticket queue (list on the left, ticket on the right; one pane at a time on narrow screens). Keyboard: `j`/`k` move through the queue, `c` creates a ticket, `/` searches. Edits (status, priority, assignee, comments) apply instantly and roll back if the server refuses them. Fonts are bundled (Public Sans, Big Shoulders Display), so nothing loads from a third party and it works air-gapped. Colors adapt to the OS light or dark setting.

## Realtime

`WS /ws/v1/subscribe` (cookie-authenticated, same-origin only) streams change hints from Postgres `LISTEN/NOTIFY` to every open browser tab, so the queue and open tickets update without reloading. Events carry ids only (`ticket.changed`, `comment.added`, `resync`); the UI refetches through the normal API, so RLS still decides what anyone can read.

- Staff hear about every ticket; everyone else only about their own. Internal notes never signal to non-staff.
- A socket closes when its access token expires (code 4401); the client refreshes the session and reconnects. It also reconnects with backoff after an outage and refetches what it shows, since NOTIFY is fire-and-forget.
- Limits: 10 connections per user; a client that falls behind is dropped and resyncs.
- Runs in the `api` role. Every api replica listens independently, so replicas need no coordination, but a load balancer in front must allow long-lived WebSocket connections.

## End-to-end tests

`web/e2e` holds Playwright tests that drive the real production binary (UI embedded) in a real browser against a scratch database: sign-in and session refresh, working a ticket as an agent, what a requester can and cannot see or do, live updates between two browsers (including a dropped connection), and responsive and dark-mode regressions.

    cd web && npx playwright install chromium   # once
    make e2e                             # builds, then runs the suite

Playwright creates and drops a new `sl_e2e_…` database for each run using the PostgreSQL client tools and a role with `CREATEDB` and `CREATEROLE`. `SL_E2E_DATABASE_URL` selects the maintenance connection (default: the `postgres` database); the application never runs against that database. Run a single file with `cd web && npx playwright test e2e/live.spec.ts`, or watch it with `--headed` / `--ui`. Failures keep a screenshot and a trace (`npx playwright show-trace <trace.zip>`). For frontend logic alone, `cd web && npm run test:unit` needs neither PostgreSQL nor a browser (Node 24+).

## CLI

    SL_USER_PASSWORD=... servicelater user create -email a@b.co -name "Ada" -role agent

Roles: `admin`, `agent`, `end_user`. The password comes from the environment or `-password-stdin`, never a flag.

## Apps

An app is a folder of YAML that customises ServiceLater. Today an app can define a **lifecycle**: the status flow of a
record type (state names, categories, the button for each move) with optional **guards** (CEL expressions that must
hold for a move, with a message when they do not). Everything the product knows about statuses comes from the
installed lifecycle. See `docs/apps-platform.md` for the design and roadmap.

    my-app/
      app.yaml          identity, version, dependencies
      default/          what the app ships (upgrades replace this)
        lifecycles/incident.yaml
      local/            optional: this instance's own changes (upgrades never touch this)

**The first-party apps are inside the binary.** At startup the server installs or upgrades `core-itsm` and
`incident-management` (change with `SL_BUNDLED_APPS`: `all`, `none` or a comma-separated list). To change one, put a
file with only what differs in `SL_APPS_LOCAL_DIR/<app-name>/`, laid out like the app's own `local/` folder:

    # $SL_APPS_LOCAL_DIR/incident-management/lifecycles/incident.yaml
    states:
      new:
        label: Backlog        # maps merge key by key; lists and scalars are replaced; null deletes a key

then run `servicelater app sync` (or restart). The directory belongs on a volume, so upgrading the image or the binary
never overwrites it, and everything you did not change still arrives with the upgrade. A bad local file is reported
and leaves the app as it was; the instance keeps running.

    servicelater app validate apps/incident-management       # check it, no database needed
    servicelater app pack apps/incident-management           # write <name>-<version>.swapp (shipped layer only)
    servicelater app install -dry-run apps/core-itsm apps/incident-management   # show the plan
    servicelater app install apps/core-itsm apps/incident-management            # all or nothing, dependencies first
    servicelater app sync [-dry-run]                          # apply the bundled apps and local changes now
    servicelater app list
    servicelater app uninstall incident-management           # records are kept and can still be closed

- Installs are **all or nothing** and validated before anything is written: manifest, dependencies, every definition,
  every guard (`record.prioity` or `priority == "high"` is rejected with the column), and that no record would be left
  in a status the new lifecycle lacks. To rename a state that records are in, set `renamed_from: old_state` on the new one.
- Updates add a new immutable version of each changed definition and reload every running instance within a moment:
  open screens pick up new labels, buttons and guards live.
- Uninstalling never deletes tickets. They fall back to a built-in flow and can still be closed. A bundled app comes
  back at the next start unless left out of `SL_BUNDLED_APPS`.
- Not available yet: forms, catalog, knowledge, roles and the rest (the validator says so), and `app dev`. Rules and
  workflows, including approvals, are available; see `docs/apps-platform.md`.
