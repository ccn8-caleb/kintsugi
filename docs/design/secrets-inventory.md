# Configs & Secrets: real inventory (Phase 7)

> **Status:** Phase 7 design · **Decided:** 2026-11-24 · **Related:** [`portal-roadmap.md` §5](./portal-roadmap.md)

## Decisions

| Question | Decision |
|---|---|
| Secret store | **AWS SSM Parameter Store** first; **OpenBao** (open-source Vault fork, KV v2) as the alternative. The OpenBao backend also works against HashiCorp Vault's KV v2 API. One backend per portal, chosen by environment variables. |
| What the portal reads | **Metadata only.** SSM: `DescribeParameters` (name, type, version, last modified, last modified by, description), never `GetParameter`. OpenBao: KV v2 `LIST` and `GET <mount>/metadata/...` (versions, created and updated times), never `<mount>/data/...`. The IAM policy / OpenBao policy can therefore deny value reads outright. |
| Values on screen | Never for anything in the store. Config values are shown only where they are already in the repository in plain text (ConfigMap `data`, `.env.example` defaults, Compose `environment:` literals). |
| Rotation in the portal | **Removed.** Today's *Rotate* only wrote an audit entry and discarded the value, which looked like rotation without being one. The portal stays write-free toward the store: each secret offers the CLI command to rotate it (`aws ssm put-parameter --overwrite …` / `bao kv put …`) in the command drawer, without the value. |
| Rotation age | A secret older than **`SECRETS_MAX_AGE_DAYS`** (default 90) since its last change is flagged. |

## 1. Three layers

1. **Declared (repository scan, no credentials).** From the checkout the portal scans:
   - Kubernetes: `ExternalSecret` (`spec.data[].remoteRef.key`, `dataFrom`), `SealedSecret` keys, `Secret` keys (names only), `ConfigMap` `data` (config, with values), workload `env[].valueFrom.secretKeyRef` / `configMapKeyRef`, and SOPS-encrypted files (keys only, values are ciphertext).
   - Compose: `env_file:` names, `${VAR}` references, `secrets:`, and `environment:` entries.
   - `.env.example`: keys (and default values, which are examples by definition).
2. **Runtime (Docker).** For watched containers: environment variable **names** (values are dropped while parsing the inspect response, before anything else sees them) and files mounted under `/run/secrets`.
3. **Store (SSM or OpenBao).** Metadata under a configured prefix.

Each item is classified as **secret** or **config**: store entries by type (SSM `SecureString`, everything in OpenBao), repository items by where they come from (`Secret`, `SealedSecret`, `ExternalSecret`, SOPS, Compose `secrets:`) or, for env keys, by name (`PASSWORD`, `SECRET`, `TOKEN`, `KEY`, `CREDENTIAL`, `PRIVATE`, `DSN`, `DATABASE_URL`).

## 2. Cross-reference

Items are matched by **store path** when the repository names one (`ExternalSecret` `remoteRef.key`), otherwise by **key name**: the last path segment of a store entry, compared case-insensitively with env keys. Findings:

| Finding | Meaning |
|---|---|
| **Missing in store** | Declared in the repository, no matching store entry |
| **Not declared** | In the store, referenced nowhere in the repository |
| **Not in runtime** | Declared for a Compose project whose watched containers lack the variable |
| **Rotation due** | Store entry unchanged for more than `SECRETS_MAX_AGE_DAYS` |

## 3. Configuration (environment variables)

| Variable | Meaning |
|---|---|
| `SECRETS_BACKEND` | `aws-ssm`, `openbao`, or empty (no store: repository and runtime layers only) |
| `SECRETS_PREFIX` | SSM path prefix (e.g. `/kintsugi/`) or OpenBao path under the mount (e.g. `apps/`) |
| `SECRETS_MAX_AGE_DAYS` | Rotation age threshold, default 90 |
| `AWS_REGION` + the standard AWS credential chain | SSM (`AWS_PROFILE`, instance/task role, `AWS_ACCESS_KEY_ID`…). `SSM_ENDPOINT` overrides the endpoint (LocalStack, moto) |
| `OPENBAO_ADDR`, `OPENBAO_TOKEN` (or `OPENBAO_TOKEN_FILE`), `OPENBAO_MOUNT` (default `secret`), `OPENBAO_NAMESPACE` | OpenBao / Vault |

Minimum permissions: SSM `ssm:DescribeParameters` only. OpenBao: `path "<mount>/metadata/<prefix>*" { capabilities = ["list", "read"] }`.

Settings → Integrations shows the backend, its reachability and how many entries it lists.

## 4. API

`GET /api/v1/secrets` (viewer) returns the inventory: items with layer flags (`declared`, `runtime`, `store`), classification, sources (file and line, container, store path), store metadata, findings, and the backend's status. Results are cached for 60 seconds; the store is queried at most once a minute.
