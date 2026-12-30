#!/usr/bin/env bash
# From repo root: pnpm install --frozen-lockfile && pnpm --dir apps/web run build && bash apps/web/scripts/test-live.sh
# Sales preview: build dist-sales-preview first, then pass sales. Pass sales-gate to check the normal build as a salesperson.
# Workspace preview: build dist-workspace-preview, then pass portal. portal-gate exercises dist instead.
# First run: admin (workspace) or admin-release (dist). Requires util-linux script for a disposable installer PTY.
# Requires Node/pnpm from the workspace, Go from backend/go.mod, Docker, OpenSSL, curl and Chrome/Chromium on PATH.
# Optional: CHROMIUM_PATH, CADDY_BIN, B0_POSTGRES_IMAGE (PG16), B0_MINIO_IMAGE, SCREENSHOT_DIR (password-free).
# WEB_TEST_LOCAL_HTTP=1 exercises the certificate-free localhost portal with Caddy.
# WEB_TEST_WORKSPACE_DIR selects a staged bundle without replacing a live preview.
set +x
set -euo pipefail
umask 077
web=$(cd "$(dirname "$0")/.." && pwd)
backend=$(cd "$web/../../backend" && pwd)
fail() { printf 'Live acceptance: %s\n' "$*" >&2; exit 1; }
(( $# <= 2 )) || fail 'usage: test-live.sh [sales|sales-gate|portal|portal-gate|admin|admin-release] [spec[:line]]'
mode=${1:-login}
dist=dist
case "$mode" in
  login) tests=(--grep-invert '@sales|@portal') ;;
  sales) dist=${WEB_TEST_WORKSPACE_DIR:-dist-sales-preview}; tests=('sales.*\.spec\.ts$' --grep-invert '@sales-gate') ;;
  sales-gate) tests=('sales.*\.spec\.ts$' --grep '@sales-gate') ;;
  portal) dist=${WEB_TEST_WORKSPACE_DIR:-dist-workspace-preview}; tests=('portal.*\.spec\.ts$' --grep '@portal\b' --grep-invert '@portal-gate\b') ;;
  portal-gate) tests=('portal.*\.spec\.ts$' --grep '@portal-gate\b') ;;
  admin|admin-release)
    [[ $mode != admin ]] || dist=${WEB_TEST_WORKSPACE_DIR:-dist-workspace-preview}
    (( $# == 1 )) || fail 'admin runs its own blank database scenario'
    command -v script >/dev/null || fail 'admin requires util-linux script'
    tests=('system-admin\.spec\.ts$') ;;
  *) fail 'usage: test-live.sh [sales|sales-gate|portal|portal-gate|admin|admin-release]' ;;
esac
if [[ $mode == portal && ${2:-} == pilot ]]; then
  tests=('portal-(acceptance|academic|matrix|pilot|preview)\.spec\.ts$' "${tests[@]:1}")
elif (( $# == 2 )); then
  [[ $mode != login && $2 =~ ^(sales|portal)(-[a-z]+)*\.spec\.ts(:[1-9][0-9]*)?$ ]] || fail 'spec filter must name a sales or portal Playwright spec, optionally with a line number'
  tests=("$2" "${tests[@]:1}")
fi
[[ $dist = /* ]] || dist="$web/$dist"
[[ -s "$dist/index.html" ]] || fail "missing $dist/index.html; build the selected web bundle first"
[[ -f "$web/node_modules/vite/bin/vite.js" && -f "$web/node_modules/@playwright/test/cli.js" ]] || fail 'install the workspace dependencies first'
for cmd in go node docker openssl curl; do command -v "$cmd" >/dev/null || fail "missing executable on PATH: $cmd"; done
if [[ -z ${CHROMIUM_PATH:-} ]]; then
  for cmd in chromium chromium-browser google-chrome google-chrome-stable chrome; do
    if CHROMIUM_PATH=$(command -v "$cmd"); then break; fi
  done
fi
[[ -x ${CHROMIUM_PATH:-} && ! -d $CHROMIUM_PATH ]] || fail 'set CHROMIUM_PATH to a Chrome/Chromium executable'
export CHROMIUM_PATH

scratch=$(mktemp -d)
export TMPDIR="$scratch" # Includes Chromium's disposable profile and Playwright's artifacts.
pg= blob= api= worker= preview=
cleanup() {
  local pid
  for pid in "$preview" "$worker" "$api"; do [[ -z $pid ]] || kill "$pid" 2>/dev/null || :; done
  for pid in "$preview" "$worker" "$api"; do [[ -z $pid ]] || wait "$pid" 2>/dev/null || :; done
  [[ -z $blob ]] || docker rm -fv "$blob" >/dev/null || :
  [[ -z $pg ]] || docker rm -fv "$pg" >/dev/null || :
  rm -rf -- "$scratch"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# No setup/config is taken from a user's DB or bucket.
commands=(./cmd/setup ./cmd/account ./cmd/api ./cmd/worker)
[[ $mode != portal ]] || commands+=(./cmd/fee-policy)
(cd "$backend" && go build -o "$scratch/" "${commands[@]}")
POSTGRES_PASSWORD=$(openssl rand -hex 24)
MINIO_ROOT_PASSWORD=$(openssl rand -hex 24)
export POSTGRES_PASSWORD MINIO_ROOT_PASSWORD MINIO_ROOT_USER=e2elocal
pg=$(docker run -d -p 127.0.0.1::5432 --tmpfs /var/lib/postgresql/data -e POSTGRES_PASSWORD "${B0_POSTGRES_IMAGE:-postgres:16.14-alpine}")
blob=$(docker run -d -p 127.0.0.1::9000 --tmpfs /data -e MINIO_ROOT_USER -e MINIO_ROOT_PASSWORD "${B0_MINIO_IMAGE:-minio/minio:RELEASE.2025-09-07T16-13-09Z}" server /data)
pg_addr=$(docker port "$pg" 5432/tcp)
S3_ENDPOINT=$(docker port "$blob" 9000/tcp)
export DATABASE_URL="postgres://postgres:${POSTGRES_PASSWORD}@${pg_addr}/postgres?sslmode=disable"
export S3_ENDPOINT S3_PUBLIC_ENDPOINT="$S3_ENDPOINT" S3_ACCESS_KEY="$MINIO_ROOT_USER" S3_SECRET_KEY="$MINIO_ROOT_PASSWORD" S3_BUCKET=e2e-acceptance S3_TLS=false S3_PUBLIC_TLS=false
# The signed object key and Host must match the browser-facing HTTPS PUT.
# Keep B0's original private test endpoint for its existing direct SDK fixture.
port=$(node -e "const s=require('node:net').createServer();s.listen(0,'127.0.0.1',()=>{console.log(s.address().port);s.close()})")
export WEB_ORIGIN="https://127.0.0.1:$port" WEB_TLS_CERT="$scratch/localhost.crt" WEB_TLS_KEY="$scratch/localhost.key"
if [[ $mode == portal* || $mode == admin* ]]; then
  unset B5_STRIPE_MODE B5_STRIPE_SECRET_KEY B5_STRIPE_PUBLISHABLE_KEY B5_STRIPE_WEBHOOK_SECRET B5_SOURCE_HOSTS B5_AI_URL B5_AI_MODEL B5_AI_TOKEN
  export S3_PUBLIC_ENDPOINT="127.0.0.1:$port" S3_PUBLIC_TLS=true S3_BUCKET=ymt-private
fi
allow_http=false
tls_args=(--cacert "$WEB_TLS_CERT")
if [[ ${WEB_TEST_LOCAL_HTTP:-0} == 1 ]]; then
  [[ ( $mode == portal || $mode == admin ) && -n ${CADDY_BIN:-} ]] || fail 'local HTTP acceptance requires portal or admin mode and CADDY_BIN'
  allow_http=true
  export WEB_ORIGIN="http://localhost:$port" S3_PUBLIC_ENDPOINT="localhost:$port" S3_PUBLIC_TLS=false
  tls_args=()
fi
await_ready() {
  local description=$1; shift
  for ((i=0;i<150;i++)); do
    if "$@"; then return; fi
    sleep 0.2
  done
  fail "$description did not become ready"
}
services_ready() { docker exec "$pg" pg_isready -q -h 127.0.0.1 -U postgres && curl --noproxy '*' -fsS --max-time 1 "http://$S3_ENDPOINT/minio/health/ready" >/dev/null 2>&1; }
await_ready 'Disposable PostgreSQL and MinIO' services_ready
[[ $(docker exec "$pg" psql -U postgres -Atc 'show server_version_num') == 16???? ]] || fail 'the test database must run PostgreSQL 16'
"$scratch/setup" init
nonce=$(openssl rand -hex 4)
if [[ $mode == login ]]; then
  E2E_USER="E2E-A-$nonce"; E2E_NAME="验收教务-$nonce"; E2E_PASSWORD=$(openssl rand -hex 24)
  E2E_MULTI="E2E-M-$nonce"; E2E_MULTI_NAME="验收多身份-$nonce"; E2E_MULTI_PASSWORD=$(openssl rand -hex 24)
  provision() { printf '%s\n' "$3" | B0_TEST_DATABASE_URL="$DATABASE_URL" "$scratch/account" provision --fixture --identifier "$1" --display-name "$2" --department E2EA --role academic >/dev/null; }
  provision "$E2E_USER" "$E2E_NAME" "$E2E_PASSWORD"
  provision "$E2E_MULTI" "$E2E_MULTI_NAME" "$E2E_MULTI_PASSWORD"
  "$scratch/account" grant --identifier "$E2E_MULTI" --department E2EB --role finance >/dev/null
  actor_env=(E2E_USER E2E_NAME E2E_PASSWORD E2E_MULTI E2E_MULTI_NAME E2E_MULTI_PASSWORD)
elif [[ $mode == admin* ]]; then
  # Keep the real installer code private to the browser test, not API/worker logs.
  E2E_BOOTSTRAP_CODE=$(cd "$scratch" && script -qec './account bootstrap' /dev/null </dev/null | tr -d '\r\n')
  [[ $E2E_BOOTSTRAP_CODE =~ ^[A-Za-z0-9_-]{43}$ ]] || fail 'the installer did not issue a code'
  actor_env=(E2E_BOOTSTRAP_CODE)
else
  actor_env=()
  actor() {
    local slot=$1 dept=$2 role=$3 name=$4 identifier="E2E-$1-$nonce" password
    password=$(openssl rand -hex 24)
    printf '%s\n' "$password" | B0_TEST_DATABASE_URL="$DATABASE_URL" "$scratch/account" provision --fixture --identifier "$identifier" --display-name "$name" --department "$dept" --role "$role" "${@:5}" >/dev/null
    printf -v "E2E_${slot}_ID" '%s' "$identifier"
    printf -v "E2E_${slot}_PASSWORD" '%s' "$password"
    actor_env+=("E2E_${slot}_ID" "E2E_${slot}_PASSWORD")
  }
  if [[ $mode == portal* ]]; then
    roles=(sales blogger academic advisor teacher finance director student editor guest)
    names=(销售 博主 教务 学管 教师 财务 主任 学生 编辑 游客)
    for i in "${!roles[@]}"; do
      role=${roles[$i]}
      actor "${role^^}" E2EA "$role" "验收${names[$i]}" --major-code STUDY
    done
    actor OTHERACADEMIC E2EB academic 异部门验收教务 --major-code OTHER
    # Both bundles exercise real business pages against this run's private tmpfs DB.
    sql=(docker exec -i "$pg" psql -XqAt -v ON_ERROR_STOP=1 -U postgres)
    "${sql[@]}" <"$web/e2e/portal-seed.sql"
    if [[ $mode == portal ]]; then
      actor DESIGNHEAD E2EA academic 设计验收教务
      actor ARTSHEAD E2EA academic 文科验收教务
      actor REVIEWER E2EA finance 独立核验财务 --major-code STUDY
      actor PREVIEW E2EA guest 全局预览管理员
      # Separate initial credential for the password gate; never mutate a shared role's password.
      E2E_PILOT_ID="PILOT-$nonce"; E2E_PILOT_PASSWORD=$(openssl rand -hex 24)
      printf '%s\n' "$E2E_PILOT_PASSWORD" | "$scratch/account" provision --identifier "$E2E_PILOT_ID" --display-name 首次登录 --department PILOT --role sales >/dev/null
      actor_env+=(E2E_PILOT_ID E2E_PILOT_PASSWORD)
      dept=$("${sql[@]}" -c "select id from departments where code='E2EA'")
      for origin in sales blogger; do
        node -e 'const [departmentId,origin]=process.argv.slice(1);
          const lines=[{key:"selling",category:"sales",group:"personnel",payee:"seller",basis:"contract_amount",rate:"0.02"}];
          if(origin==="blogger") lines.push({key:"referral",category:"blogger",group:"blogger",payee:"blogger",basis:"contract_amount",rate:"0.01"});
          console.log(JSON.stringify({departmentId,origin,version:"portal-test",approvalRef:"disposable test only",effectiveFrom:"2022-01-01",currency:"CNY",precision:2,rounding:"half_up",lines}));' \
          "$dept" "$origin" | "$scratch/fee-policy" publish >/dev/null
      done
      E2E_MAJOR_ID=$("${sql[@]}" -c "select id from majors where department_id='$dept' and code='STUDY'")
      for role in advisor teacher student; do
        binding=$("${sql[@]}" -c "select id from role_bindings where department_id='$dept' and role='$role'")
        printf -v "E2E_${role^^}_BINDING" '%s' "$binding"
        actor_env+=("E2E_${role^^}_BINDING")
      done
      # A distinct verified identity lets dispatch and journey scenarios coexist.
      actor DISPATCHSTUDENT E2EA student 资料接收学生 --major-code STUDY
      E2E_DISPATCHSTUDENT_BINDING=$("${sql[@]}" -c "select b.id from role_bindings b join login_identifiers i on i.user_id=b.user_id where i.namespace='employee' and i.normalized=upper('$E2E_DISPATCHSTUDENT_ID') and b.role='student'")
      # Independent multi-department employee. Do not change the shared role fixtures.
      actor STAFF SALESW sales 兼岗验收员工 --department-name 销售中心
      "$scratch/account" grant --identifier "$E2E_STAFF_ID" --department DESIGNW --department-name 设计中心 --role academic >/dev/null
      "$scratch/account" grant --identifier "$E2E_STAFF_ID" --department DESIGNW --role sales >/dev/null
      "$scratch/account" grant --identifier "$E2E_STAFF_ID" --department DESIGNW --role advisor --major-code ART --major-name 视觉传达 >/dev/null
      E2E_PORTAL_PG=$pg
      actor_env+=(E2E_PORTAL_PG E2E_MAJOR_ID E2E_DISPATCHSTUDENT_BINDING)
    fi
  else
    actor OWNER E2EA sales 验收销售甲
    if [[ $mode == sales ]]; then
      actor PEER E2EA sales 验收销售乙
      actor BLOGGER E2EA blogger 验收博主
      actor OTHER E2EB academic 异部门验收教务
    fi
  fi
fi

# Each API accepts precisely the browser origin of this isolated run.
if [[ $allow_http == false ]]; then
  openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=localhost -addext 'subjectAltName=DNS:localhost,IP:127.0.0.1' -keyout "$WEB_TLS_KEY" -out "$WEB_TLS_CERT" >/dev/null 2>&1
fi
APP_ADDR=127.0.0.1:0 APP_ORIGIN="$WEB_ORIGIN" APP_ALLOW_LOCAL_HTTP=$allow_http APP_TRUSTED_PROXY=127.0.0.1 "$scratch/api" >"$scratch/api.log" 2>&1 & api=$!
YMT_WECOM_ROUTES= YMT_WECOM_ORIGIN= "$scratch/worker" >"$scratch/worker.log" 2>&1 & worker=$!
await_ready 'Go API' grep -q '"msg":"listening"' "$scratch/api.log"
await_ready 'River worker' grep -q '"msg":"notification worker started"' "$scratch/worker.log"
WEB_API_TARGET="http://$(sed -n 's/^.*"address":"\(127\.0\.0\.1:[0-9]*\)".*$/\1/p' "$scratch/api.log" | head -1)"
export WEB_API_TARGET
unset DATABASE_URL POSTGRES_PASSWORD MINIO_ROOT_PASSWORD S3_SECRET_KEY S3_ACCESS_KEY
if [[ -n ${CADDY_BIN:-} ]]; then
  [[ -x $CADDY_BIN ]] || fail 'CADDY_BIN must name the Caddy executable'
  # Exercise the same route file as both real gateways.
  {
    printf '{\n admin off\n auto_https disable_redirects\n skip_install_trust\n}\n'
    printf '%s {\n bind 127.0.0.1\n' "$WEB_ORIGIN"
    if [[ $allow_http == false ]]; then printf ' tls "%s" "%s"\n' "$WEB_TLS_CERT" "$WEB_TLS_KEY"; fi
    printf ' import "%s" "%s" "%s" "%s"\n}\n' "$web/../../infra/web.routes.caddy" "${WEB_API_TARGET#http://}" "$S3_ENDPOINT" "$dist"
  } >"$scratch/Caddyfile"
  XDG_DATA_HOME="$scratch/data" XDG_CONFIG_HOME="$scratch/config" "$CADDY_BIN" run --config "$scratch/Caddyfile" >"$scratch/preview.log" 2>&1 & preview=$!
else
  pushd "$web" >/dev/null
  node node_modules/vite/bin/vite.js preview --outDir "$dist" --host 127.0.0.1 --port "$port" --strictPort >"$scratch/preview.log" 2>&1 & preview=$!
  popd >/dev/null
fi
preview_ready() { kill -0 "$preview" 2>/dev/null || { cat "$scratch/preview.log" >&2; fail 'web gateway exited'; }; curl --noproxy '*' -fsS --max-time 1 "${tls_args[@]}" "$WEB_ORIGIN/healthz" 2>/dev/null | grep -q '"status":"ok"'; }
await_ready 'Same-origin /healthz' preview_ready
if [[ -n ${CADDY_BIN:-} ]]; then
  for path in /assets/missing.js /brand/missing.png /workspace/missing.svg /ymt-private/staging/missing /api/v1/no-such-route; do
    status=$(curl --noproxy '*' -sS "${tls_args[@]}" -H 'Accept: text/html' -o /dev/null -w '%{http_code}' "$WEB_ORIGIN$path")
    [[ $status == 404 ]] || fail "unexpected SPA fallback for $path ($status)"
  done
fi
unset E2E_CERT_SPKI NODE_EXTRA_CA_CERTS
if [[ $allow_http == false ]]; then
  E2E_CERT_SPKI=$(openssl x509 -in "$WEB_TLS_CERT" -pubkey -noout | openssl pkey -pubin -outform DER | openssl dgst -sha256 -binary | openssl base64 -A)
  export E2E_CERT_SPKI NODE_EXTRA_CA_CERTS="$WEB_TLS_CERT"
fi

# Only password-free visual states are captured. Playwright owns only this run's temporary output directory.
if [[ -n ${SCREENSHOT_DIR:-} ]]; then mkdir -p -- "$SCREENSHOT_DIR"; SCREENSHOT_DIR=$(cd "$SCREENSHOT_DIR" && pwd);
else mkdir -p "$web/e2e/test-results"; SCREENSHOT_DIR=$(mktemp -d "$web/e2e/test-results/run-XXXXXXXX"); fi
export SCREENSHOT_DIR E2E_OUTPUT_DIR="$scratch/playwright" "${actor_env[@]}"
printf 'Visual evidence: %s\n' "$SCREENSHOT_DIR"
(cd "$web" && DEBUG= PWDEBUG= PW_TEST_DISABLE_ERROR_CONTEXT=1 node node_modules/@playwright/test/cli.js test --config playwright.config.ts "${tests[@]}")
