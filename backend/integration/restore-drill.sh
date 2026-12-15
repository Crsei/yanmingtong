#!/usr/bin/env bash
# Called by test-backend.sh after API, worker and all test writers have stopped.
set -euo pipefail
umask 077
: "${B0_BIN_DIR:?disposable binaries required}" "${B0_TEST_DATABASE_URL:?disposable database required}"
source_pg=${1:?source container required}
work=$(mktemp -d); pg= obj=
cleanup() { if [[ -n "$pg" ]]; then docker rm -f "$pg" >/dev/null || :; fi; if [[ -n "$obj" ]]; then docker rm -f "$obj" >/dev/null || :; fi; rm -rf -- "$work"; }
trap cleanup EXIT; trap 'exit 130' INT; trap 'exit 143' TERM
# Fail before declaring a snapshot complete if even one verified byte is unavailable.
docker exec "$source_pg" pg_dump -U postgres -Fc --no-owner -d postgres > "$work/database.dump"
"$B0_BIN_DIR/object-snapshot" pack "$work/objects"
pg=$(docker run --rm -d -p 127.0.0.1::5432 -e POSTGRES_PASSWORD "${B0_POSTGRES_IMAGE:-postgres:16.14-alpine}")
obj=$(docker run --rm -d -p 127.0.0.1::9000 -e MINIO_ROOT_USER -e MINIO_ROOT_PASSWORD "${B0_MINIO_IMAGE:-minio/minio:RELEASE.2025-09-07T16-13-09Z}" server /data)
addr=$(docker port "$pg" 5432/tcp); S3_ENDPOINT=$(docker port "$obj" 9000/tcp)
export S3_ENDPOINT S3_PUBLIC_ENDPOINT="$S3_ENDPOINT" DATABASE_URL="postgres://postgres:${POSTGRES_PASSWORD}@${addr}/postgres?sslmode=disable"
export B0_TEST_DATABASE_URL="$DATABASE_URL"
for i in {1..60}; do if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres -q && curl -fsS "http://$S3_ENDPOINT/minio/health/ready" >/dev/null 2>&1; then break; fi; if [[ $i == 60 ]]; then echo 'restore targets did not become ready' >&2; exit 1; fi; sleep 0.3; done
# Retain ACLs (including explicit PUBLIC EXECUTE revocations on grant procedures).
docker exec -i "$pg" pg_restore -U postgres --no-owner --single-transaction --exit-on-error -d postgres < "$work/database.dump"
"$B0_BIN_DIR/setup" init
"$B0_BIN_DIR/object-snapshot" restore "$work/objects"
"$B0_BIN_DIR/object-snapshot" verify "$work/objects"
# Refuse an accidental overwrite and a valid object set paired with the wrong manifest.
if "$B0_BIN_DIR/object-snapshot" restore "$work/objects" >/dev/null 2>&1; then echo 'restore accepted non-empty target' >&2; exit 1; fi
mv "$work/objects/inventory.json" "$work/valid-inventory.json"
printf '{"version":1,"inventorySha256":"%064d"}' 0 > "$work/objects/inventory.json"
if "$B0_BIN_DIR/object-snapshot" verify "$work/objects" >/dev/null 2>&1; then echo 'verify accepted a mismatched inventory' >&2; exit 1; fi
mv "$work/valid-inventory.json" "$work/objects/inventory.json"
go test -count=1 -tags=integration -v -timeout=45s ./integration -run '^TestRecoveredBackend$'
