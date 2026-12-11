#!/usr/bin/env bash
# Checks that the running stack gives the portal what docs/platform-requirements.md
# says it needs. Run from this directory after `docker compose up -d`, with both
# profiles. CI runs it (the platform-example job).
set -euo pipefail

# shellcheck source=/dev/null
if [ -f .env ]; then set -a; . ./.env; set +a; fi
bao="http://127.0.0.1:${OPENBAO_PORT:-8200}/v1"
grafana="http://127.0.0.1:${GRAFANA_PORT:-3300}"
fail() { echo "FAIL: $*" >&2; exit 1; }

# Retries a command for up to $1 seconds.
retry() {
  local deadline=$((SECONDS + $1)); shift
  until "$@"; do
    [ "$SECONDS" -lt "$deadline" ] || return 1
    sleep 3
  done
}

echo "== OpenBao"
docker compose wait openbao-setup >/dev/null || fail "openbao-setup failed (docker compose logs openbao-setup)"
token=$(docker compose exec -T openbao cat /openbao/file/portal-token)
code() { curl -s -o /dev/null -w '%{http_code}' -H "X-Vault-Token: $token" "$@"; }
expect() { # expect <code> <what> <curl args...>
  local want=$1 what=$2; shift 2
  local got; got=$(code "$@")
  [ "$got" = "$want" ] || fail "$what: HTTP $got, expected $want"
  echo "ok: $what ($got)"
}
expect 200 "the portal token lists the prefix" -X LIST "$bao/secret/metadata/kintsugi"
expect 200 "the portal token reads an entry's metadata" "$bao/secret/metadata/kintsugi/example/EXAMPLE_API_KEY"
expect 403 "the portal token can't read a value" "$bao/secret/data/kintsugi/example/EXAMPLE_API_KEY"
expect 403 "the portal token can't list outside the prefix" -X LIST "$bao/secret/metadata"

echo "== Grafana"
health() { curl -sf "$grafana/api/health" >/dev/null; }
retry 90 health || fail "Grafana doesn't answer GET /api/health"
echo "ok: GET /api/health"
dashboard=$(curl -sf -u "admin:$GRAFANA_ADMIN_PASSWORD" "$grafana/api/dashboards/uid/kintsugi-containers") ||
  fail "no dashboard with uid kintsugi-containers"
jq -e '[.dashboard.templating.list[].name] | index("container")' <<<"$dashboard" >/dev/null ||
  fail "the kintsugi-containers dashboard has no container variable"
echo "ok: dashboard kintsugi-containers with a container variable"

echo "== cAdvisor through Prometheus"
# Fresh samples only: Prometheus answers with a stopped target's last sample for a while.
samples() {
  curl -sf -u "admin:$GRAFANA_ADMIN_PASSWORD" "$grafana/api/datasources/proxy/uid/prometheus/api/v1/query" \
    --data-urlencode 'query=container_last_seen{name="kintsugi-openbao"} and timestamp(container_last_seen{name="kintsugi-openbao"}) > time() - 45' |
    jq -e '.data.result | length > 0' >/dev/null
}
retry 120 samples || fail "no cAdvisor samples for the kintsugi-openbao container"
echo "ok: container metrics by container name"
