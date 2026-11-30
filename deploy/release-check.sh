#!/usr/bin/env bash
# The check before a release (make release-check): a fresh all-in-one Compose stack from the image (SL_IMAGE,
# servicelater:latest by default; `make image` builds it), with throwaway secrets, then deploy/smoke.sh against it,
# then everything removed again, volumes included. COMPOSE picks the tool: "docker compose" (default) or podman-compose.
# TOPOLOGY=split runs the same checks against the split-role stack (web, api and worker as separate containers), so the
# proxy, the standalone api and the standalone worker's jobs (snapshots, clone packages and downloads) are proven to be wired.
# TOPOLOGY=ghcr runs them against the root compose.yaml, the file for installing from the published image (set SL_IMAGE
# to the image to prove; the release workflow does this after pushing).
# Every variable the Compose file reads is written out: podman-compose leaves ${VAR:-default} as it is when VAR is unset.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
compose=${COMPOSE:-docker compose}
topology=${TOPOLOGY:-aio}
case $topology in
aio) file="$here/compose/compose.build.yaml"; logs=app; skip_pull= ;;
split) file="$here/compose/compose.split.yaml"; logs="web api worker"; skip_pull=1 ;; # the pull needs the worker to reach the api over loopback
ghcr) file="$here/../compose.yaml"; logs=app; skip_pull= ;;
*) echo "TOPOLOGY must be aio, split or ghcr" >&2; exit 2 ;;
esac
port=8080 # the Compose file publishes 8080
work=$(mktemp -d)
env="$work/release-check.env"
cat > "$env" <<ENV
POSTGRES_PASSWORD=$(openssl rand -hex 16)
SL_JWT_SECRET=$(openssl rand -base64 48 | tr -d '\n')
SL_SECRETS_KEY=$(openssl rand -base64 32 | tr -d '\n')
SL_BOOTSTRAP_ADMIN_EMAIL=release-check@example.com
SL_BOOTSTRAP_ADMIN_PASSWORD=release-check-password
SL_IMAGE=${SL_IMAGE:-servicelater:latest}
SL_TLS=off
SL_DOMAIN=
ENV
stack() { $compose -p "slreleasecheck-$topology" -f "$file" --env-file "$env" "$@"; }
cleanup() { stack down -v >/dev/null 2>&1 || true; rm -r "$work"; }
trap cleanup EXIT

stack up -d
# The web process can serve /healthz before the upstream API finishes migrations.
if ! curl --fail --silent --show-error --retry 90 --retry-all-errors --retry-delay 1 \
	--retry-max-time 90 --max-time 3 "http://localhost:$port/api/v1/openapi.json" -o /dev/null; then
	echo "Timed out waiting for the API through the published web port" >&2
	stack logs $logs 2>&1 | tail -60
	exit 1
fi
if ! SKIP_PULL=$skip_pull "$here/smoke.sh" "http://localhost:$port" release-check@example.com release-check-password; then
	echo "--- the app's log:"
	stack logs $logs 2>&1 | tail -60
	exit 1
fi
