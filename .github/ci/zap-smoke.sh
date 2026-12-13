#!/usr/bin/env bash
# The API initially listens on loopback only. Share an isolated network
# namespace so that the API, PostgreSQL and ZAP need no published ports.
set -euo pipefail
out=$1
tmp=$(mktemp -d)
db='' api='' zap=''
cleanup() {
  for cid in "$zap" "$api" "$db"; do
    if [[ -n "$cid" ]]; then docker rm -fv "$cid" >/dev/null || true; fi
  done
  rm -rf "$tmp"
}
trap cleanup EXIT

postgres=postgres:18-alpine@sha256:0115267ab5a509022df9319c77be365cef335adb71556c75f60f5360ee247e71
alpine=alpine:3.25@sha256:69447917796609cfd4bc55d0e4989e311549510ca3c5ee4eb768e25dce5f78bc
scanner=ghcr.io/zaproxy/zaproxy:stable@sha256:d0fa70b1d435b883ed66ab97f8b50a5406dc75e9fbaeef80a8884293c8f9437c
POSTGRES_PASSWORD=$(openssl rand -hex 24)
SEED_PASSWORD=$(openssl rand -hex 24)
JWT_SIGNING_KEY=$(openssl rand -hex 32)
ZAP_API_KEY=$(openssl rand -hex 24)
export POSTGRES_PASSWORD SEED_PASSWORD JWT_SIGNING_KEY ZAP_API_KEY
export DATABASE_URL="postgres://postgres:$POSTGRES_PASSWORD@127.0.0.1:5432/ek1_test_zap?sslmode=disable"

CGO_ENABLED=0 GOOS=linux go build -mod=readonly -trimpath -o "$tmp/" ./cmd/...
chmod 755 "$tmp"
db=$(docker run -d --network none -e POSTGRES_DB=ek1_test_zap -e POSTGRES_PASSWORD "$postgres")
for _ in {1..60}; do
  if docker exec "$db" pg_isready -q -h 127.0.0.1 -U postgres -d ek1_test_zap; then break; fi
  sleep 1
done
docker exec "$db" pg_isready -q -h 127.0.0.1 -U postgres -d ek1_test_zap
isolated=(--network "container:$db" --cap-drop ALL --security-opt no-new-privileges)
app=("--user=65532:65532" --read-only --mount "type=bind,src=$tmp,dst=/app,readonly" -e DATABASE_URL)
docker run --rm "${isolated[@]}" "${app[@]}" -e SEED_PASSWORD "$alpine" /app/seed
api=$(docker run -d "${isolated[@]}" "${app[@]}" -e JWT_SIGNING_KEY "$alpine" /app/server)
zap=$(docker run -d "${isolated[@]}" -e ZAP_API_KEY -e SEED_PASSWORD --entrypoint sh "$scanner" \
  -c 'exec zap.sh -daemon -host 127.0.0.1 -port 8090 -config "api.key=$ZAP_API_KEY"')
docker exec -i "$zap" python3 - < .github/ci/zap-smoke.py > "$tmp/report.json"
cp "$tmp/report.json" "$out"
