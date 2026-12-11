#!/bin/sh
# `docker compose run --rm bao <args>`: the bao CLI with the root token that
# setup.sh saved on the data volume at the first start.
set -eu
BAO_TOKEN=$(sed -n 's/.*"root_token": *"\([^"]*\)".*/\1/p' /openbao/file/init.json)
export BAO_TOKEN
exec bao "$@"
