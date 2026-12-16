#!/usr/bin/env bash
# Run only against disposable containers. No connection to an existing DB/bucket is accepted.
set -euo pipefail
cd "$(dirname "$0")/.."
case "${1:-all}" in
  b0) cases='^TestB0' ;;
  pilot) cases='^(TestB0|TestB0PasswordSecurity|TestB0SystemAdmin|TestB0SystemWorkspace|TestB0ExistingOrganizationCannotBootstrap|TestB1|TestB2Fulfillment|TestB2DeliveryReminders|TestB2BulkDeliveries|TestB6WorkbookExports|TestB6PilotPerformance)$' ;;
  import) ;;
  b1) cases='^TestB1' ;;
  b[2-6]) cases="^TestB${1#b}" ;;
  all) cases='^TestB[0-6]' ;;
  *) echo 'usage: test-backend.sh [b0|b1|b2|b3|b4|b5|b6|import|pilot|all]' >&2; exit 2 ;;
esac
B0_BIN_DIR=$(mktemp -d); export B0_BIN_DIR
pg= blob=
cleanup() {
  local status=$?
  # Diagnostics are from this run's ephemeral database only. Do not dump
  # statement text, bound parameters, connection strings or account passwords.
  if [[ $status != 0 && -n "$pg" ]]; then docker logs "$pg" 2>&1 | sed -n 's/^.* ERROR:  /PostgreSQL: /p' >&2 || :; fi
  if [[ -n "$blob" ]]; then docker rm -f "$blob" >/dev/null || :; fi
  if [[ -n "$pg" ]]; then docker rm -f "$pg" >/dev/null || :; fi
  rm -rf -- "$B0_BIN_DIR"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
export POSTGRES_PASSWORD="$(openssl rand -hex 24)" MINIO_ROOT_USER=ymtcheck MINIO_ROOT_PASSWORD="$(openssl rand -hex 24)"
export S3_BUCKET=ymt-check S3_ACCESS_KEY="$MINIO_ROOT_USER" S3_SECRET_KEY="$MINIO_ROOT_PASSWORD" S3_TLS=false S3_PUBLIC_TLS=false
pg=$(docker run -d --rm -p 127.0.0.1::5432 -e POSTGRES_PASSWORD "${B0_POSTGRES_IMAGE:-postgres:16.14-alpine}")
blob=$(docker run -d --rm -p 127.0.0.1::9000 -e MINIO_ROOT_USER -e MINIO_ROOT_PASSWORD "${B0_MINIO_IMAGE:-minio/minio:RELEASE.2025-09-07T16-13-09Z}" server /data)
pgaddr=$(docker port "$pg" 5432/tcp); S3_ENDPOINT=$(docker port "$blob" 9000/tcp); export S3_ENDPOINT S3_PUBLIC_ENDPOINT="$S3_ENDPOINT"
export DATABASE_URL="postgres://postgres:${POSTGRES_PASSWORD}@${pgaddr}/postgres?sslmode=disable" B0_TEST_DATABASE_URL="postgres://postgres:${POSTGRES_PASSWORD}@${pgaddr}/postgres?sslmode=disable"
export B0_INBOX_TEST_DATABASE_URL="$B0_TEST_DATABASE_URL"
for i in {1..60}; do
  if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres -q && curl -fsS "http://$S3_ENDPOINT/minio/health/ready" >/dev/null 2>&1; then break; fi
  if [[ $i == 60 ]]; then echo 'PostgreSQL or S3 readiness timed out' >&2; exit 1; fi
  sleep 0.5
done
go build -o "$B0_BIN_DIR/" ./cmd/...
"$B0_BIN_DIR/setup" init
B0_ALLOW_DB_RESET=yes "$B0_BIN_DIR/setup" db-down-all
"$B0_BIN_DIR/setup" db-up
"$B0_BIN_DIR/setup" init
if [[ ${1:-all} == import || ${1:-all} == pilot ]]; then
  go test -count=1 -tags=integration -v -timeout=4m ./internal/batch ./cmd/import-data
  if [[ $1 == import ]]; then exit 0; fi
  go test -count=1 ./cmd/account ./internal/identity ./internal/exports ./internal/wecom ./internal/inbox
else
  go test -count=1 ./cmd/api ./cmd/account ./cmd/fee-policy ./cmd/import-data ./internal/...
fi
go test -count=1 -tags=integration -v -timeout=6m ./integration -run "$cases"
if [[ ${1:-all} == all || ${1:-all} == b6 ]]; then bash integration/restore-drill.sh "$pg"; fi
if [[ ${1:-all} == all ]]; then go test -count=1 -tags=integration ./internal/batch ./cmd/import-data -run '^(TestBatchImport|TestOperatorControls)$'; fi
