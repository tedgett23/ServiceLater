# Deployment reference

The [quickstart](../README.md#quickstart-with-docker) runs PostgreSQL 17 and ServiceLater on a single host. The same image can serve the UI, API, and background jobs together or run each role separately. The [production setup guide](install.md) covers HTTPS, instance settings, and people.

## Choose a Compose stack

Run these commands from the repository root after filling in `.env`.

| Use case | Command |
| --- | --- |
| Published release, all roles together | `docker compose up -d` |
| Build and run this checkout | `SL_IMAGE=servicelater:latest docker compose -f deploy/compose/compose.build.yaml --env-file .env up -d --build` |
| Separate web, API, and worker services | `docker compose -f deploy/compose/compose.split.yaml --env-file .env up -d --scale api=3` |

The root [compose.yaml](../compose.yaml) pins a released image for linux/amd64 and linux/arm64. Override it with `SL_IMAGE` in `.env`. The source-build and split files default to `servicelater:latest` from this checkout. Set a local tag explicitly when building so your new image has a local name. To deploy the published release in the split stack, set `SL_IMAGE` to its full registry name and version.

In a split deployment, route traffic to the web service, which proxies `/api` and `/ws` to the API, or route those paths directly at your load balancer. Share the JWT and secrets keys across replicas. API and worker processes need the same app overrides and attachment and snapshot storage. The split stack shares named volumes on one host. Across hosts, use shared storage for the local app layer and shared storage or S3 for files. `SL_WORKER_CONCURRENCY` controls how many background jobs each process runs at once (default 4).

For Podman, see the [install notes](install.md#install-without-a-checkout). Use an absolute path for `-f` and set `SL_IMAGE` explicitly for the stack you're running. The tested podman-compose 1.3 ignores `--scale`.

## Keeping existing volumes

Compose groups containers and named volumes by project name. The new root file defaults to `servicelater-app`. If you previously downloaded `docker-compose.ghcr.yml` or ran a stack under `deploy/compose/`, preserve its project name before switching files, even if the installation directory stays the same.

1. Use `docker compose ls` to find the running instance's **NAME**. For a stopped instance, inspect the labels of its existing database volume with `docker volume inspect <volume>` and look for `com.docker.compose.project`.
2. Keep the original `.env`, keys, and passwords. Set `COMPOSE_PROJECT_NAME` in that file to the exact old name (or keep using the same `-p` flag). With podman-compose 1.3, pass `-p <old-name>` on every command to override the manifest name. Carry over any custom ports, mounts, and TLS settings from the old manifest.
3. Check `docker compose config --volumes` and `docker compose ps -a` with the new file. For an existing all-in-one installation, the latter should list the original containers if they still exist. Run `docker compose up -d` and check an existing ticket or attachment.

For multiple independent installations on a host, give each its own project name and host port. `docker compose down` keeps named volumes. Adding `-v` deletes them, including the database, attachments, snapshots, certificates, and local app overrides.

## The database

Postgres 17. The user in the connection string owns the database and runs the migrations, which need:

- **`CREATEROLE`**: migration 00017 creates the login role SQL queries run as, `<database>_query` (docs/query.md),
  and the server sets that role's password whenever it starts serving queries, so the owner keeps needing it (and,
  on Postgres 16 and later, admin rights on that role, which it has because it created it). The Compose files'
  Postgres user is a superuser, so they need nothing more. On a managed or shared Postgres: `ALTER ROLE servicelater
  CREATEROLE` before the first start.
- The extensions `pg_trgm` and `pgcrypto`, which ship with Postgres and are trusted, so the owner creates them.
- `pg_hba.conf` must let `<database>_query` sign in by password (SCRAM) from the api servers, as it lets the owner. The
  server sets that role's password itself, derived from a key in the database, so there is nothing to configure.

`deploy/smoke.sh` runs a query, so `make release-check` fails if any of this is missing.

**Never as a superuser** (security review M6, 0.9.1). The Compose files' Postgres user (`POSTGRES_USER`) is a
superuser, and so are many hand-made logins. Given one, the server does not keep using it: at every start it makes
sure of a non-superuser role, `<database>_owner` (`CREATEROLE`, nothing more), gives it the database and everything
in it, lets it act as `servicelater_app` and `<database>_query`, and sets its password, derived from the secrets key
(`SL_SECRETS_KEY`; a new key changes it). The migrations and every connection after that use the owner, and the
superuser's connections are closed, so a mistake in a query can never reach a superuser's powers (`COPY ... TO
PROGRAM`, for one). Nothing needs changing: an existing install is handed over at its first start on 0.9.1, and a
new one from the start. `pg_hba.conf` must let `<database>_owner` sign in by password like the given user (the Compose
files' Postgres does). To keep the given login as it is, set `SL_DATABASE_HARDEN=off`; a login that is not a
superuser is always used as given (then it needs `CREATEROLE` as above). Without a secrets key the server stays on the
superuser and warns at startup. Command-line tools (`servicelater user create`, `app sync`...) connect as the given
login; anything they create is handed over at the next start. Where the database is on another host, use TLS
(`sslmode=verify-full` in `SL_DATABASE_URL`).

## Upgrading

Read the release notes and take a snapshot in **Admin → Backups** before upgrading. Set `SL_IMAGE` in the original `.env` to the full image name and new version, then run these commands from the installation directory.

```sh
docker compose pull
docker compose up -d
docker compose exec app /servicelater version
```

The server migrates the database under an advisory lock and upgrades bundled apps on startup. The `apps-local` volume keeps your local overrides. For split deployments, use the split Compose file and replace the API and worker replicas with the new image.

Databases created with the pre-consolidation migrations, including v0.2.0, cannot upgrade in place to the consolidated schema. Preserve your original database and backups when planning that migration.

## Rate limits

Admin → Rate limits sets how much one caller may do: API requests a minute for a person and for an API key (a key
may have its own limit on its service account's page), sign-in attempts and their window, calls a webhook takes a
minute, SQL queries an hour and at once, SMS codes an hour, and live connections per person. Each api server counts
API requests in memory and shares its counts through Postgres once a second (the unlogged `rate_counts` table), so
the limit holds across replicas to within a second's traffic, and a request costs no database work for it. Responses
carry `RateLimit-Limit`, `RateLimit-Remaining` and `RateLimit-Reset`; a refused one is 429 with `Retry-After`.
Requests with no session (signing in, webhooks, signed file links) are limited by their own settings, not per address:
put a per-address limit in the proxy or load balancer in front if you need one. `SL_MAX_LIVE_CONNS` is no longer
read (the server warns if it is set).

## Backups

Three layers, for different things (design: docs/backup-and-clone.md). Use the first for everyday snapshots and
restores, and one of the other two for disaster recovery in production.

**Whatever you use, keep the secrets key (`SL_SECRETS_KEY`) somewhere safe and apart from the backups.** Stored
passwords and tokens, and ServiceLater snapshots, cannot be read without it. Keep `apps-local` too.

### ServiceLater snapshots (built in)

Admin → Backups (`instance:backup`, admins): take a snapshot now, on a schedule (cron and time zone), keep the
newest few plus one a day and one a week, download one, upload one from another instance, restore one. A snapshot is
every table from one consistent moment, compressed and encrypted under the secrets key, optionally with the
attachment files kept in a folder. Taking one blocks nobody; restoring one replaces everything in one transaction
(the instance shows a maintenance screen meanwhile, a restore that fails changes nothing, and everyone signs in
again). A snapshot from an older version is migrated up after loading; one from a newer version is refused.

- **Where they go**: the snapshots folder (`SL_SNAPSHOTS_DIR`, default `/data/snapshots`, the `snapshots` volume in
  the Compose files) or the S3 bucket of Admin → Storage, under `<prefix>snapshots/`. On a cluster, the worker takes
  and restores them and the api serves downloads, so a folder must be shared by both (the split Compose file mounts
  the same volume on each), or use S3. Copy folder snapshots off the host as well.
- **Command line**, for scripts and for an instance whose web UI cannot start: `servicelater snapshot create
  [-o file] [-attachments]`, `servicelater snapshot verify <file>`, `servicelater snapshot restore -yes
  [-change-schema] [-attachments] <file>`. It needs the same `SL_DATABASE_URL` and `SL_SECRETS_KEY` as the server.
  Restoring from the command line while servers run makes their requests wait for the restore's locks; stop them
  first if it will take long.
- **Size and speed**, measured: 200,000 tickets and 400,000 comments (a 244 MB database) made a 16 MB snapshot in
  half a second and restored in about 15 seconds.
- **Not to the second**: a snapshot is the moment it was taken. For recovery to any point, add one of the layers
  below.
- **Clone packages** (Admin → Clones, `instance:clone`): copies of production's records and people for UAT or
  development, filtered and optionally masked by a profile, encrypted with a passphrase you choose. They are made by
  the worker into the same folder (`.slclone` files) or under `<prefix>clones/` in S3, and stay until deleted.
  `servicelater clone package -profile uat -passphrase-file f` and `servicelater clone verify -passphrase-file f
  <file>` do the same from the command line. Load one into a UAT or development instance under Admin → Clone in:
  upload, preview with the passphrase, apply. It replaces that instance's records (it is unavailable meanwhile and
  everyone signs in again), keeps its settings, secrets, single sign-on and the people on its keep list, and turns
  off outbound email, SMS, Teams, incoming mail, workflow calls, schedules and webhooks until you turn each back on.
  An instance marked production refuses clones unless you allow it there. Instead of uploading, a UAT instance can
  pull a fresh package from production (Admin → Clone in → Source, with a pull key made under the profile on
  production), by hand or on a schedule; it must reach production's address over https.

### The database host's backups (managed Postgres)

On RDS, Cloud SQL or Azure Database for PostgreSQL, turn on automated backups with point-in-time recovery (PITR) and
set the retention you need. Restoring makes a new database server: point `SL_DATABASE_URL` at it and restart. Nothing
in ServiceLater needs to change; the attachments bucket (if S3) has its own versioning and lifecycle rules.

### Continuous archiving with pgBackRest (self-hosted Postgres)

For a self-hosted database, pgBackRest keeps full and incremental backups plus the write-ahead log, to a folder or
S3, so you can restore to any second. In outline, for the Compose stack's `db` service:

1. Use a Postgres image with pgBackRest installed (the official `postgres:17` image plus the `pgbackrest` package),
   and a volume or bucket for its repository.
2. In `postgresql.conf`: `archive_mode = on`, `archive_command = 'pgbackrest --stanza=servicelater archive-push %p'`,
   `wal_level = replica`.
3. `/etc/pgbackrest/pgbackrest.conf`:

   ```ini
   [global]
   repo1-path=/var/lib/pgbackrest
   repo1-retention-full=4
   # or repo1-type=s3 with repo1-s3-bucket, repo1-s3-endpoint, repo1-s3-region and credentials
   [servicelater]
   pg1-path=/var/lib/postgresql/data
   ```
4. Once: `pgbackrest --stanza=servicelater stanza-create`. Then schedule `pgbackrest --stanza=servicelater
   --type=full backup` weekly and `--type=incr` daily (cron on the host, or a sidecar).
5. To restore: stop the servers and Postgres, then `pgbackrest --stanza=servicelater --delta restore` (add
   `--type=time --target="2026-11-24 09:15:00+00"` for a moment), start Postgres, then the servers.

pgBackRest's own documentation covers encryption, retention and S3 in full. Test a restore before you need one.
