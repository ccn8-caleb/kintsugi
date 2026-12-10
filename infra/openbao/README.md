# OpenBao (development secret store)

A local [OpenBao](https://openbao.org) server (the open-source fork of HashiCorp Vault) for Kintsugi's **Configs & Secrets** page, which reads its metadata. It's the open-source alternative to AWS SSM Parameter Store ([design](../../docs/design/secrets-inventory.md)).

| | |
| --- | --- |
| Server | OpenBao 2.7, one node, Raft storage on the `openbao-data` volume |
| UI and API | `http://127.0.0.1:8200` (`OPENBAO_PORT`; this machine only) |
| From the portal container | `http://openbao:8200` (it joins the portal's `portal_default` network) |
| Unsealing | automatic, with a static key in `secrets/unseal.key`: restarts come back unsealed |
| Secrets for Kintsugi | KV v2 at `secret/`, under `secret/kintsugi/…` |
| Cloud credentials | AWS and Azure secrets engines at `aws/` and `azure/` (optional plugins, see [Cloud credentials](#cloud-credentials-for-other-projects)) |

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
5. Raises the token auth mount's maximum lease to one year, if it's lower. OpenBao caps every token's TTL at the mount's maximum, periodic tokens' too, and the default is 32 days: without this, the tokens below would expire after 32 days.
6. Issues the portal's token (periodic, one year, no default policy) to `secrets/portal-token`, or renews the existing one back to a full year.
7. With `-seed`: writes random placeholder values for every secret the repository declares, under `secret/kintsugi/portal/…` and `…/monitoring/…`. Existing secrets are left alone, so real values you've stored are never overwritten.
8. With `-portal-env <file>`: sets `SECRETS_BACKEND=openbao`, `SECRETS_PREFIX=kintsugi`, `OPENBAO_ADDR=http://openbao:8200`, `OPENBAO_MOUNT` and `OPENBAO_TOKEN` in that (gitignored) env file, replacing earlier values.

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

## Cloud credentials for other projects

OpenBao can also hand other projects' tools **short-lived AWS and Azure credentials** through its
secrets engines. build-helpers uses this for its real-cloud tests: one run gets an STS session and a
new Azure client secret, revoked when it ends. Each step below can safely be run again.

```sh
go run ./cmd/baosetup -cloud-engines
aws iam create-access-key --user-name <engine-user> | go run ./cmd/baosetup -aws-root
az ad app credential reset --id <engine-app-id> --years 1 | go run ./cmd/baosetup -azure-root -azure-subscription <id>
go run ./cmd/baosetup -consumer <project> -consumer-aws-role-arn <arn> -consumer-azure-app-object-id <id>
```

1. **`-cloud-engines`** installs the AWS and Azure engines. In OpenBao 2.x they're **external
   plugins**, not part of the server. `baosetup` downloads pinned releases from
   [openbao-plugins](https://github.com/openbao/openbao-plugins) (AWS `v0.3.3`, Azure `v0.23.1`)
   into `plugins/`, and **refuses any archive whose SHA-256 differs** from the digest recorded in
   `cmd/baosetup/cloud.go`. It then registers the binaries in the catalog by their own digests and
   mounts them at `aws/` and `azure/`. The server reads `plugins/` as its `plugin_directory`,
   mounted read-only. To upgrade a plugin, change its version and digests in `cloud.go` (from the
   release's `checksums-secrets-<engine>.txt`) and run this again.
2. **`-aws-root` / `-azure-root`** give an engine its own identity's first credential, **on
   stdin**, straight from the cloud CLI. OpenBao then rotates it at once, so the key you piped in
   stops working and only OpenBao knows the one in use. A new key can take a minute to work, so
   the rotation is retried.
3. **`-consumer <project>`** sets up a project:
   - its engine roles: `aws/roles/<project>` assumes the given IAM role, and `azure/roles/<project>`
     adds secrets to the given app;
   - a `consumer-<project>` policy that can read its credentials, its own
     `secret/kintsugi/<project>/…`, and the Azure engine's non-secret config, and revoke its own
     leases, and nothing else;
   - a token in `secrets/<project>-token` (mode 0600), renewed by later runs.
   `-consumer-ttl` (default `3h`) caps how long credentials live.

The engines' identities, and how narrow they are, belong to the consuming project. For
build-helpers they're in its `testenv/bootstrap` templates, and its guide
(`docs/guides/reference-environments.md`) has the exact commands. For a role on an existing app,
the Azure engine's identity needs only Microsoft Graph's `Application.ReadWrite.OwnedBy`, if it's
made an owner of that app and of its own app (for `rotate-root`). The engine's own docs ask for the
tenant-wide `Application.ReadWrite.All`, but Graph accepts `OwnedBy` for every call the engine
makes on apps it owns.

Engine credentials aren't KV entries, so they don't appear on the *Configs & Secrets* page.

## `secrets/` (gitignored, mode 0700)

| File | What | If lost |
| --- | --- | --- |
| `unseal.key` | decrypts the stored data | the data can't be opened: `docker compose down -v` and start again |
| `init.json` | root token, recovery key | no admin access; start again as above |
| `portal-token` | the portal's metadata-only token | run `baosetup` again (issues a new one; rerun with `-portal-env`) |
| `<project>-token` | a consumer's token (`-consumer`) | run `baosetup -consumer <project>` again |

Back up `unseal.key` and `init.json` together with the `openbao-data` volume if the data matters. To start from scratch: `docker compose down -v && rm -r secrets`, then the steps above.

## Not for production as is

Plain HTTP, a static unseal key on the same disk as the data, a single node and a root token in a file are fine for a development box. For production use TLS, a KMS or HSM seal, and an auth method (AppRole or Kubernetes) instead of a long-lived token.
