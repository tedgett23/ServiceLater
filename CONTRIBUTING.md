# Developing ServiceLater

The Go backend lives in `backend/`, the SvelteKit UI in `web/`, and the bundled IT service management apps in `apps/`. The production build embeds the UI and the apps in the Go binary.

## Run locally

Install Go matching [backend/go.mod](backend/go.mod), Node.js 24 with npm, Make, and Docker with Compose v2. The image build and CI also use Node.js 24. From the repository root, install the web dependencies and start the development database.

```sh
(cd web && npm ci)
make dev-db
```

The development stack runs PostgreSQL 17 on port 5432 and creates a scratch database for tests. If you already have a development database from the old root `docker-compose.dev.yml`, use its original project name to keep the same volume. For example, set `export DEV_PROJECT=servicelater` if that was its name. A new dev stack uses `servicelater-dev`.

Run these in separate terminals from the repository root.

```sh
make dev-backend
```

```sh
make dev-web
```

Open the local URL Vite prints and sign in as `admin@localhost` with `admin-password`. Vite proxies API and live-update requests to the backend on port 8080. Use `make sync-apps` to reapply bundled apps and local YAML from `apps-local/` while the backend runs.

## Test and build

| Command | What it runs |
| --- | --- |
| `make test` | Go tests, web unit tests, and Svelte checks |
| `make check` | The same checks plus Go linting (requires golangci-lint v2) |
| `make apps-validate` | Validation of each bundled app |
| `make build` | The production UI and the binary at `backend/bin/servicelater` |
| `make e2e` | A production build and the Playwright browser suite |

Go tests truncate a dedicated database, `servicelater_test` by default. If your dev volume predates it, run `make dev-test-db`. An override in `SL_TEST_DATABASE_URL` must name a database ending in `_test`. Migration tests need a role with `CREATEDB` and `CREATEROLE`. The dev Compose role has both.

For browser tests, install PostgreSQL client tools and run `(cd web && npx playwright install chromium)` once. Each run creates and removes its own database. Set `SL_E2E_DATABASE_URL` to choose the maintenance connection. To run one spec, build with `make e2e` once, then run `(cd web && npx playwright test e2e/tickets.spec.ts)`.

After changing an API route or handler, run `make openapi` to regenerate the API reference. Tests check that it matches the routes. Use `make sqlc` to regenerate database query code.

## Check a release image

`make release-check` builds the image and exercises a disposable all-in-one deployment. `make release-check-split` exercises the web, API, and worker services separately. Both run the [smoke test](deploy/smoke.sh) and remove the test volumes afterward. With Podman, use `CONTAINER=podman COMPOSE=podman-compose`, adding `BUILD_FLAGS=--network=host` if required for the build.

The [release workflow](.github/workflows/release.yml) verifies the version and commit, runs both local-image checks, publishes the image for amd64 and arm64, and smoke-tests the pushed image with the root [compose.yaml](compose.yaml).
