# ServiceLater

ServiceLater is a self-hosted IT service desk for tracking incidents, routing requests, and managing changes. Agents work from a shared queue. Requesters can file tickets, order from the service catalog, and follow their requests.

![The ServiceLater incident queue with a VPN ticket open, showing its assignee, priority, and time to resolution](docs/images/incident-queue.png)

## Quickstart with Docker

You need Docker with Compose v2, OpenSSL, and port 8080. The stack runs two containers, ServiceLater and PostgreSQL 17. The released image includes the UI, API, background workers, and all seven first-party apps.

**1. Get the files.** For a fresh installation from a checkout, run the following. You can also [download just the two release files](docs/install.md#install-without-a-checkout) and continue at step 2. For an existing instance, [keep its Compose project name and volumes](docs/deploy.md#keeping-existing-volumes).

```sh
git clone https://github.com/tedgett23/ServiceLater.git
cd ServiceLater
(umask 077 && cp -i .env.example .env)
```

**2. Set up your first login.** Run these commands and paste each result into the corresponding setting in `.env`. Also set `SL_BOOTSTRAP_ADMIN_EMAIL` to your email and `SL_BOOTSTRAP_ADMIN_PASSWORD` to a temporary password of at least eight characters.

```sh
openssl rand -hex 24       # POSTGRES_PASSWORD
openssl rand -base64 48    # SL_JWT_SECRET
openssl rand -base64 32    # SL_SECRETS_KEY
```

Keep a copy of `SL_SECRETS_KEY` in a password manager. You'll need it to restore snapshots and read stored credentials.

**3. Start ServiceLater.**

```sh
docker compose up -d
docker compose logs -f app
```

When the log shows `listening`, press Ctrl+C to leave the logs. Open [localhost:8080](http://localhost:8080) and sign in with the admin account you configured. Choose **Incidents → New incident**, enter a **Summary**, and select **Create ticket**. The incident opens with its own `INC` reference.

In **Admin → Users**, select your account and change its password. Clear both bootstrap values in `.env` and run `docker compose up -d` again.

## Where next?

- [Set up for production](docs/install.md) — HTTPS, email, storage, backups, and inviting your team.
- [Customize an app](apps/README.md) — change a form or workflow and keep your changes through upgrades.
- [Develop locally](CONTRIBUTING.md) — run the Go backend and Svelte frontend, then run the tests.
- [Browse the documentation](docs/README.md) — operations, API access, authentication, and architecture.
