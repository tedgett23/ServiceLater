#!/usr/bin/env bash
# The check before a release (make release-check): a fresh all-in-one Compose stack from the image (SL_IMAGE,
# servicelater:latest by default; `make image` builds it), with throwaway secrets, then deploy/smoke.sh against it,
# then everything removed again, volumes included. COMPOSE picks the tool: "docker compose" (default) or podman-compose.
# TOPOLOGY=split runs the same checks against the split-role stack (web, api and worker as separate containers), so the
# proxy, the standalone api and the standalone worker's jobs (snapshots, clone packages and pulls) are proven to be wired.
# Every variable the Compose file reads is written out: podman-compose leaves ${VAR:-default} as it is when VAR is unset.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
compose=${COMPOSE:-docker compose}
topology=${TOPOLOGY:-aio}
case $topology in
aio) file=docker-compose.yml; logs=app; skip_pull= ;;
split) file=docker-compose.split.yml; logs="web api worker"; skip_pull=1 ;; # the pull needs the worker to reach the api over loopback
*) echo "TOPOLOGY must be aio or split" >&2; exit 2 ;;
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
stack() { $compose -p "slreleasecheck-$topology" -f "$here/compose/$file" --env-file "$env" "$@"; }
cleanup() { stack down -v >/dev/null 2>&1 || true; rm -r "$work"; }
trap cleanup EXIT

stack up -d
for _ in $(seq 1 90); do curl -fsS "http://localhost:$port/healthz" >/dev/null 2>&1 && break; sleep 1; done
if ! SKIP_PULL=$skip_pull "$here/smoke.sh" "http://localhost:$port" release-check@example.com release-check-password; then
	echo "--- the app's log:"
	stack logs $logs 2>&1 | tail -60
	exit 1
fi
