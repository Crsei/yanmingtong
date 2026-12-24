#!/usr/bin/env bash
# Regenerate into an isolated tree: this check never rewrites checked-in source.
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
tmp=$(mktemp -d); trap 'rm -rf -- "$tmp"' EXIT
mkdir -p "$tmp"/{contracts,backend/internal/{httpapi,identity},backend/db/migrations}
cp "$root/contracts/openapi.yaml" "$tmp/contracts/"
cp "$root/backend/internal/httpapi/oapi-codegen.yaml" "$tmp/backend/internal/httpapi/"
cp "$root/backend/sqlc.yaml" "$tmp/backend/"
cp "$root/backend/db/migrations/"{00001_identity,00005_contracts,00022_preview_grants,00024_password_change,00028_system_administrators,00030_system_workspace,00049_workspace_roster,00050_work_identities,00051_department_admin}.sql "$tmp/backend/db/migrations/"
cp "$root/backend/internal/identity/queries.sql" "$tmp/backend/internal/identity/"
(cd "$tmp/backend/internal/httpapi" && go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0 -config oapi-codegen.yaml ../../../contracts/openapi.yaml)
(cd "$tmp/backend" && sqlc generate -f sqlc.yaml)
(cd "$root" && pnpm --filter @yanmingtong/api-client exec openapi-typescript "$tmp/contracts/openapi.yaml" -o "$tmp/schema.d.ts")
diff -u "$root/backend/internal/httpapi/contract.gen.go" "$tmp/backend/internal/httpapi/contract.gen.go"
diff -ru "$root/backend/internal/identity/idstore" "$tmp/backend/internal/identity/idstore"
diff -u "$root/packages/api-client/src/schema.d.ts" "$tmp/schema.d.ts"
echo 'OpenAPI Go/TypeScript and sqlc generated artifacts match.'
