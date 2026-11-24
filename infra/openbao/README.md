# OpenBao (development secret store)

A local [OpenBao](https://openbao.org) server (the open-source fork of HashiCorp Vault) for Kintsugi's **Configs & Secrets** page, which reads its metadata. It's the open-source alternative to AWS SSM Parameter Store ([design](../../docs/design/secrets-inventory.md)).

| | |
| --- | --- |
| Server | OpenBao 2.7, one node, Raft storage on the `openbao-data` volume |
| UI and API | `http://127.0.0.1:8200` (`OPENBAO_PORT`; this machine only) |
| From the portal container | `http://openbao:8200` (it joins the portal's `portal_default` network) |
| Unsealing | automatic, with a static key in `secrets/unseal.key`: restarts come back unsealed |
| Secrets for Kintsugi | KV v2 at `secret/`, under `secret/kintsugi/…` |

The container carries `kintsugi.watch=true` and shows up on *Platform Containers*.

## Start

The portal stack must be up first (`portal_default` network).

```sh
cd infra/openbao
go run ./cmd/baosetup -key-only        # creates secrets/unseal.key
docker compose up -d
go run ./cmd/baosetup -seed -portal-env ../../portal/.env.container
cd ../../portal && docker compose --profile container up -d --force-recreate portal
```

`baosetup` is safe to run again at any time. It:

1. Creates the unseal key (32 random bytes) if missing.
2. Initializes the server the first time; the **root token** and **recovery key** go to `secrets/init.json` (mode 0600).
3. Enables KV v2 at `secret/`.
4. Writes the `kintsugi-portal` policy: `list` and `read` on `secret/metadata/kintsugi/*` only, so the portal can describe secrets but **can't read a value** (it gets 403).
5. Issues the portal's token (periodic, one year, no default policy) to `secrets/portal-token`, or renews the existing one.
6. With `-seed`: writes random development values under `secret/kintsugi/portal/…`, `…/monitoring/…` and one undeclared `…/legacy/OLD_WEBHOOK_TOKEN`, so the page shows matched, missing and not-declared items. Existing secrets are left alone.
7. With `-portal-env <file>`: sets `SECRETS_BACKEND=openbao`, `SECRETS_PREFIX=kintsugi`, `OPENBAO_ADDR=http://openbao:8200`, `OPENBAO_MOUNT` and `OPENBAO_TOKEN` in that (gitignored) env file, replacing earlier values.

Nothing secret is printed. For `npm run dev` the tool prints the variables to export, with `OPENBAO_TOKEN_FILE` pointing at `secrets/portal-token`.

## Use it

Sign in to the UI with the root token from `secrets/init.json` (method: Token), or use the CLI inside the container:

```sh
docker exec -it -e BAO_TOKEN="$(jq -r .root_token secrets/init.json)" openbao sh
bao kv list -mount=secret kintsugi/portal
bao kv put -mount=secret kintsugi/portal/DATABASE_URL value=-      # type the value, then Ctrl-D
bao kv metadata put -mount=secret -custom-metadata=owner=platform kintsugi/portal/DATABASE_URL
```

Store a secret at `secret/kintsugi/<project>/<NAME>`, where `NAME` is the variable the repository declares (`DATABASE_URL`, `GRAFANA_ADMIN_PASSWORD`…): Kintsugi matches by that last segment. The page's **Rotate…** button gives the `bao kv patch` command for an entry. The portal caches the inventory for a minute; **Refresh** reloads it.

## `secrets/` (gitignored, mode 0700)

| File | What | If lost |
| --- | --- | --- |
| `unseal.key` | decrypts the stored data | the data can't be opened: `docker compose down -v` and start again |
| `init.json` | root token, recovery key | no admin access; start again as above |
| `portal-token` | the portal's metadata-only token | run `baosetup` again (issues a new one; rerun with `-portal-env`) |

Back up `unseal.key` and `init.json` together with the `openbao-data` volume if the data matters. To start from scratch: `docker compose down -v && rm -r secrets`, then the steps above.

## Not for production as is

Plain HTTP, a static unseal key on the same disk as the data, a single node and a root token in a file are fine for a development box. For production use TLS, a KMS or HSM seal, and an auth method (AppRole or Kubernetes) instead of a long-lived token.
