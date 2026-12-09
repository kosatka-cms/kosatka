#!/usr/bin/env bash
# Integration tests on MySQL and PostgreSQL (go test -tags
# dbintegration): starts them from docker-compose.test.yml, runs the tests, stops them.
#   ./scripts/test_db.sh            - every integration test (the example module's too)
#   ./scripts/test_db.sh ./internal/infrastructure/sqldialect/...
# The two servers' tests run at once, a go test of its own each, its
# lines marked with the server: a package's tests run one by one, and
# internal/app's take minutes on each. A go test has 20 minutes; flags
# for it go in GOTESTFLAGS (a -timeout there wins).
set -euo pipefail
cd "$(dirname "$0")/.."

compose="docker compose -f docker-compose.test.yml -p kosatka-test"
trap '$compose down -v >/dev/null 2>&1' EXIT
$compose up -d --wait

mysql_dsn="root:test@tcp(127.0.0.1:33306)/?parseTime=true"
postgres_dsn="postgres://postgres:test@127.0.0.1:35432/postgres?sslmode=disable"

pkgs=("$@")
all=""
[[ ${#pkgs[@]} -eq 0 ]] && pkgs=(./...) && all=1

# on <server> - the tests on that server alone (testdb.Each skips a
# server without its DSN); every test: the example module's too
# (examples/hello, a Go module of its own).
on() {
  if [[ "$1" == mysql ]]; then
    export KOSATKA_TEST_MYSQL_DSN="$mysql_dsn" KOSATKA_TEST_POSTGRES_DSN=""
  else
    export KOSATKA_TEST_MYSQL_DSN="" KOSATKA_TEST_POSTGRES_DSN="$postgres_dsn"
  fi
  go test -tags dbintegration -count=1 -timeout 20m ${GOTESTFLAGS:-} "${pkgs[@]}"
  if [[ -n "$all" ]]; then
    (cd examples/hello && go test -tags dbintegration -count=1 -timeout 20m ${GOTESTFLAGS:-} ./...)
  fi
}

pids=()
for server in mysql postgres; do
  (on "$server" 2>&1 | awk -v mark="$(printf '%-8s | ' "$server")" '{ print mark $0; fflush() }') &
  pids+=("$!")
done
failed=0
for pid in "${pids[@]}"; do
  wait "$pid" || failed=1
done
exit "$failed"
