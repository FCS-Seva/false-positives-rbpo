#!/bin/sh
set -eu

cd "$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)"
: "${SEED_PASSWORD:?set SEED_PASSWORD}"
: "${JWT_SIGNING_KEY:?set JWT_SIGNING_KEY}"
case "$JWT_SIGNING_KEY" in
    *[!0-9a-fA-F]*)
        printf '%s\n' 'JWT_SIGNING_KEY must contain only hex characters' >&2
        exit 1
        ;;
esac
if [ "${#JWT_SIGNING_KEY}" -ne 64 ]; then
    printf '%s\n' 'JWT_SIGNING_KEY must encode 32 random bytes as 64 hex characters' >&2
    exit 1
fi
docker compose config --quiet

running_api="$(docker compose ps --status running --quiet api)"
if [ -n "$running_api" ]; then
    docker compose ps api
    test "$(docker inspect --format '{{.State.Health.Status}}' "$running_api")" = healthy
    exit
fi

docker compose up --detach --wait --wait-timeout 120 db
docker compose build api
docker compose run --rm seed
docker compose up --detach --no-build --wait --wait-timeout 120 api
docker compose ps
