#!/bin/sh
# The image test: the server starts as deploy-kit runs it (unprivileged, read-only root
# filesystem, only /tmp and /data writable, no capabilities), reaches Postgres through the same
# DATABASE_URL and PG* variables deploy/env/omnigent/base.env gives it, answers /health, and lists
# Vibe among its harnesses (server/config.yaml).
#
#   sh scripts/image-test.sh IMAGE
set -eu

image=${1:?usage: image-test.sh IMAGE}
name=omnigent-image-test-$$
port=${OMNIGENT_TEST_PORT:-18000}

cleanup() {
  docker rm -f "$name" "$name-db" >/dev/null 2>&1 || true
  docker network rm "$name" >/dev/null 2>&1 || true
}
trap cleanup EXIT

uid=$(docker image inspect --format '{{.Config.User}}' "$image")
[ "$uid" = "10001:10001" ] || { echo "image runs as '$uid', want 10001:10001" >&2; exit 1; }

docker network create "$name" >/dev/null
docker run -d --name "$name-db" --network "$name" \
  -e POSTGRES_USER=omnigent -e POSTGRES_PASSWORD=test -e POSTGRES_DB=omnigent_db \
  "${POSTGRES_IMAGE:-postgres:17-alpine}" >/dev/null
i=0
until docker exec "$name-db" pg_isready -U omnigent -d omnigent_db >/dev/null 2>&1; do
  i=$((i + 1))
  [ "$i" -lt 60 ] || { echo "postgres did not start" >&2; exit 1; }
  sleep 1
done

docker run -d --name "$name" --network "$name" \
  --read-only --tmpfs /tmp --tmpfs /data:uid=10001,gid=10001 \
  --cap-drop ALL --security-opt no-new-privileges \
  -e HOST=0.0.0.0 -e PORT=8000 -e ARTIFACT_DIR=/data/artifacts \
  -e OMNIGENT_ADMIN_CREDENTIALS_PATH=/data/admin-credentials \
  -e DATABASE_URL=postgresql+psycopg:///omnigent_db \
  -e PGHOST="$name-db" -e PGPORT=5432 -e PGUSER=omnigent -e PGPASSWORD=test \
  -p "127.0.0.1:$port:8000" "$image" >/dev/null

i=0
until curl -fsS "http://127.0.0.1:$port/health" >/dev/null 2>&1; do
  i=$((i + 1))
  if [ "$i" -ge 90 ] || [ "$(docker inspect --format '{{.State.Running}}' "$name")" != true ]; then
    echo "the server did not answer /health" >&2
    docker logs "$name" 2>&1 | tail -40 >&2
    exit 1
  fi
  sleep 2
done

running=$(docker exec "$name" id -u)
[ "$running" = 10001 ] || { echo "the server runs as uid $running" >&2; exit 1; }
docker exec "$name" python -c '
from omnigent.harness_plugins import harness_catalog
rows = {row["id"]: row["label"] for row in harness_catalog()}
raise SystemExit(0 if rows.get("acp:vibe") == "Vibe" else f"no Vibe among the harnesses: {rows}")' ||
  { echo "the server does not list Vibe; see server/config.yaml, and whether it can read it:" >&2
    docker exec "$name" ls -la /etc/omnigent >&2 || true; exit 1; }
echo "image $image: /health answers, lists Vibe, runs as uid 10001 on a read-only root"
