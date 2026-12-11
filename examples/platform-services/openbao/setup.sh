#!/bin/sh
# Runs on every `docker compose up` (the openbao-setup service), and changes only
# what's missing:
#   1. The first time, initializes OpenBao and saves the root token and recovery
#      keys on the data volume (init.json); the static seal unseals it.
#   2. KV version 2 at secret/.
#   3. The policy kintsugi-portal: list and read on secret/metadata/kintsugi/*,
#      metadata only (docs/platform-requirements.md).
#   4. The portal's token, saved on the data volume (portal-token); renewed each run,
#      so it lasts a year after the last `up`. Print it with:
#        docker compose exec openbao cat /openbao/file/portal-token
#   5. An example entry, kintsugi/example/EXAMPLE_API_KEY, with a random value.
set -eu

# bao status: 0 unsealed, 2 sealed or not initialized, 1 unreachable.
status() { rc=0; bao status >/dev/null 2>&1 || rc=$?; echo "$rc"; }
tries=0
while [ "$(status)" = 1 ]; do
  tries=$((tries + 1)); [ "$tries" -le 60 ] || { echo "OpenBao didn't answer at $BAO_ADDR" >&2; exit 1; }
  sleep 1
done

init=/openbao/file/init.json
rc=0; bao operator init -status >/dev/null 2>&1 || rc=$?
if [ "$rc" = 2 ]; then
  umask 077
  bao operator init -format=json > "$init.tmp"
  mv "$init.tmp" "$init"
  echo "Initialized OpenBao; the root token and recovery keys are in the openbao-data volume (init.json)."
fi
[ -s "$init" ] || { echo "OpenBao is initialized but $init is missing: setup needs its root token" >&2; exit 1; }

tries=0
until [ "$(status)" = 0 ]; do
  tries=$((tries + 1)); [ "$tries" -le 60 ] || { echo "OpenBao is still sealed" >&2; exit 1; }
  sleep 1
done

BAO_TOKEN=$(sed -n 's/.*"root_token": *"\([^"]*\)".*/\1/p' "$init")
export BAO_TOKEN

if ! bao secrets list -format=json | grep -q '"secret/"'; then
  bao secrets enable -path=secret -version=2 kv
fi

bao policy write kintsugi-portal - <<'HCL' >/dev/null
# Kintsugi's portal lists entries and reads their metadata (version, dates),
# never their values.
path "secret/metadata/kintsugi/*" {
  capabilities = ["list", "read"]
}
HCL

# A periodic token has no maximum age: each run renews it for its period, a year.
# Token periods are capped by the token method's maximum (32 days by default).
bao auth tune -max-lease-ttl=8760h token/ >/dev/null
token=/openbao/file/portal-token
if [ -s "$token" ] && bao token renew "$(cat "$token")" >/dev/null 2>&1; then
  :
else
  umask 077
  bao token create -policy=kintsugi-portal -no-default-policy -orphan -period=8760h \
    -display-name=kintsugi-portal -field=token > "$token.tmp"
  mv "$token.tmp" "$token"
  echo "Created the portal's token. Print it with: docker compose exec openbao cat /openbao/file/portal-token"
fi

# A newly mounted KV engine can refuse writes for a moment while it upgrades.
if ! bao kv metadata get -mount=secret kintsugi/example/EXAMPLE_API_KEY >/dev/null 2>&1; then
  tries=0
  until head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n' |
      bao kv put -mount=secret kintsugi/example/EXAMPLE_API_KEY value=- >/dev/null 2>&1; do
    tries=$((tries + 1)); [ "$tries" -le 30 ] || { echo "Couldn't write the example entry" >&2; exit 1; }
    sleep 1
  done
  echo "Wrote the example entry kintsugi/example/EXAMPLE_API_KEY."
fi
echo "OpenBao is ready for Kintsugi."
