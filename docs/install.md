# Installing ServiceLater

This walks through a new installation from the published image, from an empty machine to an instance ready for
people to use. It takes about fifteen minutes. For what each piece is and the other ways to deploy (split roles,
building your own image, the database's requirements, backups in depth), see [deploy.md](deploy.md).

You end up with two containers: Postgres 17, and ServiceLater doing every job (the web UI, the API and the background
workers). The first-party apps (incidents, changes, problems, the CMDB, knowledge, the service catalog) are inside the
image and install themselves on the first start.

## 1. What you need

- A Linux machine with Docker and Docker Compose v2 (`docker compose version`), or Podman with podman-compose. The
  image is published for linux/amd64 and linux/arm64.
- `curl` and `openssl`.
- Port 8080 free, or 443 if ServiceLater is to serve HTTPS itself (step 7).
- For HTTPS: a DNS name that points at the machine.

## 2. Download the two files

Into an empty folder of their own; this folder is where you run every command below.

```sh
mkdir servicelater && cd servicelater
V=v0.4.1   # the release to install
curl -fsSLo docker-compose.ghcr.yml https://raw.githubusercontent.com/tedgett23/ServiceLater/$V/deploy/compose/docker-compose.ghcr.yml
curl -fsSLo .env https://raw.githubusercontent.com/tedgett23/ServiceLater/$V/.env.example
chmod 600 .env
```

`docker-compose.ghcr.yml` is the stack; `.env` holds its settings and secrets, so keep it readable only by you.

## 3. Fill in the `.env`

Make the two secrets:

```sh
openssl rand -base64 48                                                  # for SL_JWT_SECRET
docker run --rm ghcr.io/tedgett23/servicelater:0.4.1 secrets gen-key     # for SL_SECRETS_KEY
```

Then edit `.env` and set:

| Setting | Value |
|---|---|
| `POSTGRES_PASSWORD` | A long random password (`openssl rand -hex 24`). |
| `SL_JWT_SECRET` | The first value above. Signs sign-in sessions. |
| `SL_SECRETS_KEY` | The second value above. Encrypts stored secrets (the mail password, S3 keys, single sign-on client secrets) and snapshots. |
| `SL_BOOTSTRAP_ADMIN_EMAIL` | Your email address: the first admin's sign-in. |
| `SL_BOOTSTRAP_ADMIN_PASSWORD` | A password for that admin, at least 8 characters. You remove it again in step 5. |
| `SL_IMAGE` | Uncomment it, pinned to the release: `ghcr.io/tedgett23/servicelater:0.4.1`. |

**Keep a copy of `SL_SECRETS_KEY` somewhere other than this machine and its backups** (a password manager). Without
it, stored secrets cannot be read and snapshots cannot be restored, and a snapshot kept next to its key protects
nothing.

Leave `SL_DATABASE_URL` alone: the Compose file builds the database address itself.

With Podman: podman-compose does not fill in a default for a variable missing from the `.env`, so every variable the
Compose file uses must be in it. The example `.env` has them all; keep `SL_TLS=off` and an empty `SL_DOMAIN=` rather
than deleting them.

## 4. Start it

```sh
docker compose -f docker-compose.ghcr.yml --env-file .env up -d
docker compose -f docker-compose.ghcr.yml --env-file .env logs -f app
```

(With Podman, `podman-compose` in place of `docker compose`, and the Compose file named by its full path:
`-f "$PWD/docker-compose.ghcr.yml"`.)

On the first start the server waits for Postgres, creates the schema, installs the apps and creates the admin. The
log shows `listening` when it is ready, usually within half a minute. Stop following the log with Ctrl+C (the
containers keep running), then check:

```sh
curl -fsS http://localhost:8080/healthz            # ok
docker compose -f docker-compose.ghcr.yml --env-file .env exec app /servicelater version   # servicelater 0.4.1 (...)
```

Open `http://<this machine>:8080` and sign in as the admin.

## 5. Secure the admin account

1. Admin → Users → yourself → **Password**: set a new password. The one in `.env` has been on disk in plain text.
2. Remove the `SL_BOOTSTRAP_ADMIN_EMAIL` and `SL_BOOTSTRAP_ADMIN_PASSWORD` lines from `.env`, then run the `up -d`
   command from step 4 again so the container no longer carries them. (They only ever act on an empty database, but
   there is no reason to keep a password in a file.)

## 6. Settings

In the admin section (Admin, in the navigation):

1. **Instance** (Platform → Instance): name the instance and keep its environment **Production**. Instances that are
   not production show a banner on every page, and copying another instance's data over a production one (Clone in)
   is refused unless you allow it.
2. **Email** (Platform → Email): the **Base URL**, the address people open ServiceLater at
   (`https://servicelater.example.com`). Links in emails and the single sign-on redirect are built from it. Then the
   mail server, and **Send a test email**. Until email is on, people are told about things only by the bell.
3. **Storage** (Platform → Storage): where attachments go. The default, a folder, is the `attachments` volume and
   needs nothing more; or choose S3 and test it.
4. **Backups** (Platform → Backups): turn on **Take snapshots on a schedule** (by default 02:00 UTC every day, keeping the last 7,
   one a day for 14 days and one a week for 8 weeks), and **Take a snapshot now** to see it work. Snapshots in the
   folder are on the `snapshots` volume, on this machine: copy them somewhere else too, or keep them in S3. See
   [deploy.md, Backups](deploy.md#backups) for the database host's own backups as well.
5. Optional: **Sign-in** (single sign-on with OIDC; passwords can then be kept for admins only), **Incoming email**
   (replies become comments, mail can file incidents), **Messaging** (SMS and Microsoft Teams).

## 7. HTTPS

Pick one:

- **Your own proxy or load balancer** terminates TLS and forwards to port 8080. Keep `SL_TLS=off`. It must pass
  WebSocket upgrades on `/ws` (live updates) and allow request bodies of at least 20 MB (files are uploaded in
  parts of 16 MB).
- **ServiceLater does it itself**, with a certificate from Let's Encrypt. Set `SL_TLS=auto` and `SL_DOMAIN=<the DNS
  name>` in `.env`. In `docker-compose.ghcr.yml`, under `app`, add `SL_ADDR: ":8443"` to `environment` and change
  `ports` to `["443:8443"]`. Port 443 must be reachable from the internet: the certificate is issued over it (the
  TLS-ALPN challenge), so nothing listens on port 80. Run `up -d` again. Certificates are kept on the `certs`
  volume and renewed on their own.
- **Your own certificate**: `SL_TLS=files` with `SL_TLS_CERT` and `SL_TLS_KEY` naming files you mount into the
  container, and the same `SL_ADDR`/`ports` change.

Then set the Base URL (step 6) to the `https://` address.

## 8. People and teams

- **Users** (People → Users): add people with a role: **Admin**, **Agent** (works tickets) or **End user** (files
  and follows their own). With single sign-on, people are created as end users when they first sign in.
- **Groups** (People → Groups): the teams tickets are routed to. The shipped service catalog's workflows name
  Procurement, Desktop Support, Service Desk, HR, Facilities and People managers: create those (or change the
  catalog items) before people order from it.
- **Roles** (People → Roles): grant more than a base role gives, to people or whole groups (Change manager, CAB
  member, Knowledge manager...).

The instance is now ready to use.

## Upgrading

Take a snapshot first (Admin → Backups → **Take a snapshot now**). Then point `SL_IMAGE` in `.env` at the new release and run:

```sh
docker compose -f docker-compose.ghcr.yml --env-file .env pull
docker compose -f docker-compose.ghcr.yml --env-file .env up -d
```

The server migrates the database and upgrades the first-party apps as it starts. Your own changes to the apps, made
in the admin pages or as files on the `apps-local` volume, are kept. Read the release's notes first:
`git tag -n100 vX.Y.Z` in a checkout, or the tag on GitHub.

## When something is wrong

- **Logs**: `docker compose -f docker-compose.ghcr.yml --env-file .env logs app` (and `db`).
- **`set in .env` when starting**: a required setting is empty: `POSTGRES_PASSWORD`, `SL_JWT_SECRET` or
  `SL_SECRETS_KEY`.
- **Locked out of the admin account**: create another admin from the command line (the password is read from stdin,
  so it stays out of the process list):

  ```sh
  docker compose -f docker-compose.ghcr.yml --env-file .env exec -T app \
    /servicelater user create -email you@example.com -name "Your name" -role admin -password-stdin
  ```

  Type the password, press Enter, then Ctrl+D.
- **"Reconnecting…" stays on screen**: live updates cannot reach `/ws`. Behind a proxy, it must pass WebSocket
  upgrades.
- **Postgres of your own** instead of the bundled one: point `SL_DATABASE_URL` at it in the Compose file and read
  [deploy.md, The database](deploy.md#the-database) first; the owning role needs `CREATEROLE`.

## Starting over

```sh
docker compose -f docker-compose.ghcr.yml --env-file .env down -v
```

`-v` **deletes the volumes**: the database, attachments, snapshots and certificates. Without it, `down` only stops
and removes the containers, and `up -d` brings back the same instance.
