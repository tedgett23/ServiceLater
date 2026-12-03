# Set up ServiceLater for a team

Follow the [Docker quickstart](../README.md#quickstart-with-docker) through first sign-in. The sections below cover installing without Git and preparing the instance for people to use.

## Install without a checkout

On a machine with Docker Compose v2, curl, OpenSSL, and port 8080 available, download the two installation files into a new directory. These URLs use the published `v0.10.0` tag, so the commands are the same as in a checkout.

```sh
mkdir servicelater && cd servicelater
release=https://raw.githubusercontent.com/tedgett23/ServiceLater/v0.10.0
curl -fsSLo compose.yaml "$release/compose.yaml"
(umask 077 && curl -fsSLo .env "$release/.env.example")
```

Continue at **step 2** of the [quickstart](../README.md#quickstart-with-docker). Replace the example database password in the downloaded file.

With podman-compose, set `SL_IMAGE=ghcr.io/tedgett23/servicelater:0.10.0` explicitly in `.env` and keep `SL_TLS=off` and `SL_DOMAIN=` present. Use `podman-compose -f "$PWD/compose.yaml" --env-file "$PWD/.env"` in place of `docker compose`. After changing the admin password, leave the two bootstrap settings empty.

## HTTPS

Give the instance a DNS name. Choose how to serve HTTPS before inviting anyone to sign in.

| Setup | Configuration |
| --- | --- |
| Existing reverse proxy or load balancer | Terminate TLS at the proxy and forward requests to port 8080 with `SL_TLS=off`. Allow WebSocket upgrades on `/ws` and request bodies of at least 20 MB for file uploads. Set `SL_TRUSTED_PROXIES` to the proxy's address (or range) and have it send `X-Forwarded-For`, so sign-in limits count each person from their own address rather than everyone from the proxy's. |
| Let's Encrypt in ServiceLater | Set `SL_TLS=auto` and `SL_DOMAIN` to the DNS name in `.env`. Under `app.environment` in `compose.yaml`, add `SL_ADDR: ":8443"`. Change `app.ports` to `["443:8443"]`. Allow incoming traffic on port 443 for the TLS-ALPN challenge. Certificates persist in the `certs` volume. |
| Your own certificate | Use the same address and port mapping, set `SL_TLS=files`, mount the certificate and key into the app container, and set `SL_TLS_CERT` and `SL_TLS_KEY` in `app.environment` to their container paths. |

Run `docker compose up -d` to apply changes. Set **Admin → Email → Base URL** to the public HTTPS address. Email links and the single sign-on redirect use this address.

## Instance settings

- **Admin → Instance** gives the instance a name and environment. Choose **Production** for a live service desk. Production instances restrict incoming clones.
- **Admin → Email** configures outgoing mail. Use **Send a test email** to check delivery.
- **Admin → Storage** controls where attachments live. The default uses the `attachments` volume. You can also configure and test an S3 bucket.
- **Admin → Backups** lets you enable scheduled snapshots and take your first snapshot. Keep a copy off this host and store the secrets key separately. See [backup and recovery](deploy.md#backups).
- **Admin → Sign-in** configures [single sign-on](auth.md). Incoming email and messaging can also be configured in Admin.

## People and teams

In **Admin → Users**, add people as agents to work tickets or as end users to file and follow requests. Single sign-on creates end users on their first sign-in.

Use **Admin → Groups** to create the teams that receive tickets. The bundled catalog routes work to Procurement, Desktop Support, Service Desk, HR, Facilities, and People managers. Create the groups you use or change those catalog items before accepting orders. Under **Admin → Roles**, grant additional roles to people or groups.

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| Compose reports `set in .env` | Check that `POSTGRES_PASSWORD`, `SL_JWT_SECRET`, and `SL_SECRETS_KEY` have values in the installation directory's `.env`. |
| The sign-in page is unavailable | Run `docker compose logs app db` and check `curl -fsS http://localhost:8080/healthz` for the default HTTP setup. |
| The UI keeps showing “Reconnecting…” | Check that the proxy forwards WebSocket upgrades on `/ws`. |
| A stack appears empty after a file move | Check the [original Compose project name and volumes](deploy.md#keeping-existing-volumes) before doing any work in that instance. |

If you're locked out of the admin account, create another admin from the installation directory. Type the password on stdin, press Enter, then Ctrl+D.

```sh
docker compose exec -T app /servicelater user create \
  -email you@example.com -name "Your name" -role admin -password-stdin
```

For routine updates, follow the [upgrade instructions](deploy.md#upgrading).
