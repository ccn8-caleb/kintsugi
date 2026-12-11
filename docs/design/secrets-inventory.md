# Configs & Secrets: real inventory (Phase 7)

> **Status:** Built (Phase 7); several locations decided, not built (§5, decision 004) · **Decided:** 2026-11-24 · **Related:** [`portal-roadmap.md` §5](./portal-roadmap.md)

## Decisions

| Question | Decision |
|---|---|
| Secret store | **AWS SSM Parameter Store** first; **OpenBao** (open-source Vault fork, KV v2) as the alternative. The OpenBao backend also works against HashiCorp Vault's KV v2 API. One backend per portal, chosen by environment variables. Several at once, with rotation through the store and a second approver: §5 (decision 004). |
| What the portal reads | **Metadata only.** SSM: `DescribeParameters` (name, type, version, last modified, last modified by, description), never `GetParameter`. OpenBao: KV v2 `LIST` and `GET <mount>/metadata/...` (versions, created and updated times), never `<mount>/data/...`. The IAM policy / OpenBao policy can therefore deny value reads outright. |
| Values on screen | Never for anything in the store. Config values are shown only where they are already in the repository in plain text (ConfigMap `data`, `.env.example` defaults, Compose `environment:` literals). |
| Rotation in the portal | **Removed.** Today's *Rotate* only wrote an audit entry and discarded the value, which looked like rotation without being one. The portal stays write-free toward the store: each secret offers the CLI command to rotate it (`aws ssm put-parameter --overwrite …` / `bao kv put …`) in the command drawer, without the value. |
| Rotation age | A secret older than **`SECRETS_MAX_AGE_DAYS`** (default 90) since its last change is flagged. |

## 1. Three layers

1. **Declared (repository scan, no credentials).** From the checkout the portal scans:
   - Kubernetes: `ExternalSecret` (`spec.data[].remoteRef.key`, `dataFrom`), `SealedSecret` keys, `Secret` keys (names only), `ConfigMap` `data` (config, with values), workload `env[].valueFrom.secretKeyRef` / `configMapKeyRef`, and SOPS-encrypted files (keys only, values are ciphertext).
   - Compose: `env_file:` names, `${VAR}` references, `secrets:`, and `environment:` entries.
   - `.env.example`: keys (and default values, which are examples by definition).
2. **Runtime (Docker).** For watched containers: environment variable **names** (values are dropped while parsing the inspect response, before anything else sees them) and files mounted under `/run/secrets`. A container counts for an item only if it belongs to a **Compose project the repository declares the item for** (the Compose file's `name:`, else its folder; `.env.example` files belong to the project of the Compose file beside them, else their folder). Common names such as `POSTGRES_PASSWORD` would otherwise match unrelated projects on the same host. Runtime data never creates items on its own.
3. **Store (SSM or OpenBao).** Metadata under a configured prefix.

Each item is classified as **secret** or **config**: store entries by type (SSM `SecureString`, everything in OpenBao), repository items by where they come from (`Secret`, `SealedSecret`, `ExternalSecret`, SOPS, Compose `secrets:`) or, for env keys, by name: `PASSWORD`, `SECRET`, `TOKEN`, `KEY`, `CREDENTIAL`, `PRIVATE`, `DSN` make a secret, unless the name ends like a setting about one (`_URL`, `_ENABLED`, `_SECURE`, `_ID`, `_PATH`, `_BACKEND`…: `OAUTH_TOKEN_URL`, `COOKIE_SECURE`). Connection strings (`DATABASE_URL`, `REDIS_URL`, `*_DSN`…) are secrets, since they usually embed a password.

## 2. Cross-reference

Items are matched by **store path** when the repository names one (`ExternalSecret` `remoteRef.key`), otherwise by **key name**: the last path segment of a store entry, compared case-insensitively with env keys. Findings:

| Finding | Meaning |
|---|---|
| **Missing in store** | Declared in the repository, no matching store entry |
| **Not declared** | In the store, referenced nowhere in the repository |
| **Not in runtime** | Declared for a Compose project whose watched containers lack the variable |
| **Rotation due** | Store entry unchanged for more than `SECRETS_MAX_AGE_DAYS` |
| **Hard-coded** | A secret written as a literal value in the repository (Compose `environment:`, a plain Kubernetes `Secret`) |

## 2a. Where each item should live

Every item also gets a suggested **placement** with a reason ([`config-placement.md`](../config-placement.md) explains the rules for readers):

| Placement | Rule |
|---|---|
| `store` | every secret |
| `shared` | a config declared under the same name by more than one project |
| `environment` | a config whose name ends like an address or identity (`_URL`, `_HOST`, `_ADDR`, `_ISSUER_URL`, `_CLIENT_ID`, `_EMAIL`, `_GID`…) |
| `git` | everything else, including wiring (values built only from `${…}`) |

The Configs table is grouped by placement. It is advisory: no finding is raised for a config in a different place.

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

**Local development:** any OpenBao or Vault server works: the [example stack](../../examples/platform-services/README.md), or a dev server (`bao server -dev`); [`platform-requirements.md`](../platform-requirements.md#secret-store) has the policy.

## 4. API

`GET /api/v1/secrets` (viewer) returns the inventory: items with layer flags (`declared`, `runtime`, `store`), classification, sources (file and line, container, store path), store metadata, findings, and the backend's status. Results are cached for 60 seconds; the store is queried at most once a minute.

## 5. Several locations (planned, decision 004)

> **Status:** Decided in [decision 004](../decisions/004-kintsugi-reads-several-secret-stores-and-rotates-only-through-the-store.md) (2026-12-10). Nothing in this section is built. §1–4 describe what works today.

Today the store layer is one backend. This section describes how it becomes several **locations**, each a store Kintsugi can list without reading values. It also covers how each location gets its credentials, how a rotation is requested, approved and started, and how certificates are tracked (§5.8).

### 5.1 Locations and credentials

A location is a name, a store type, where the store is, a prefix, and where its credentials come from. There are two ways to define them, and both can be used at once:

- **In *Settings → Secret locations*** (admin). Each change is confirmed (§5.6) and written to the audit log. Locations are stored in the database (table `secret_locations`).
- **In a file**, for deployments kept as code. Locations from the file show in *Settings* as read-only, marked *from file*. A name used in both is an error at start-up. The file holds no secrets, so it can be committed with the deployment:

```yaml
# SECRETS_LOCATIONS_FILE, e.g. /etc/kintsugi/secret-locations.yaml
locations:
  - name: home
    type: openbao
    address: https://bao.example.net
    mount: secret
    prefix: apps/
    credentials: { tokenFile: /run/secrets/openbao_token }
  - name: aws-prod
    type: aws-secretsmanager
    region: eu-west-1
    prefix: prod/
    credentials: { awsRoleArn: "arn:aws:iam::111122223333:role/kintsugi-reader" }
    rotate: provider                                 # §5.6; omit for commands only
  - name: azure-prod
    type: azure-keyvault
    vault: kv-prod-example
    credentials: { azure: default }                  # workload identity, managed identity, az login
```

- **New settings:** `SECRETS_LOCATIONS_FILE` (a path; empty means none). Add it to `portal/.env.example`.
- **Existing settings keep working:** with no file and no locations in *Settings*, `SECRETS_BACKEND` and its settings make one location named after the backend. Setting `SECRETS_BACKEND` while other locations exist is an error at start-up, so it's never unclear which one applies.
- **Checked when saved and at start-up:**
  - names are unique;
  - types are known;
  - a credential source is given where the type needs one.

  A location that fails to connect doesn't stop the portal: it shows as unreachable (§5.5).

**Credential sources.** Each location picks one. Which ones are offered depends on how the portal is set up:

| Source | What the admin gives | Notes |
|---|---|---|
| **The provider's own identity** (recommended) | Nothing, or an identifier: an AWS profile or role ARN to assume, an Azure client ID, a GCP service account to impersonate | Workload identity, managed identity, instance or task role, application default credentials. No key is stored anywhere. |
| **OpenBao cloud engines** | The OpenBao location to use and the consumer name | Short-lived AWS or Azure credentials from OpenBao's AWS or Azure secrets engine, through a role set up for Kintsugi, renewed before they expire. |
| **Token file** | A path | For OpenBao, and for keys mounted by the platform (`/run/secrets/…`). |
| **Entered credential** | An access key, client secret or token, pasted in *Settings* | See below. |

An **entered credential** has these rules:
- **Write-only:** once saved, it's never sent to the browser, logged or shown again. *Settings* shows only that it's set, when, and by whom.
- **Encrypted at rest:** in the app, with AES-256-GCM and a key id stored next to each value. This is the encryption the cloud-hosting design (§5) plans for authenticator secrets, generalised to one app key. **Entered credentials aren't offered until that exists.**
- **Its own age is a finding** (*Rotation due*, `SECRETS_MAX_AGE_DAYS`), so the key Kintsugi itself uses gets rotated too.

**Setting up the reader identity.** For each location, *Settings* shows the least-privilege setup to create its identity, ready to copy:
- the IAM policy JSON for Secrets Manager or SSM;
- the `az role assignment create … --role "Key Vault Reader"` command;
- the GCP role binding;
- the OpenBao policy.

With `rotate: provider` it adds the one rotation permission (§5.6). Kintsugi doesn't create cloud identities itself, which would need admin rights in the cloud.

### 5.2 Store types

Each type is a `Store` (`portal/internal/secrets/store.go`). Its permissions are checked against the provider's documentation and the actual API calls before its pull request (**[guess]** for everything in this table until then):

| Type | Lists with | Least permission | Extra metadata | Rotation |
|---|---|---|---|---|
| `openbao` (built) | KV v2 `LIST` + `metadata/` | `list`, `read` on `<mount>/metadata/<prefix>*` | custom metadata | command; `provider` for database static roles |
| `aws-ssm` (built) | `DescribeParameters` | `ssm:DescribeParameters` | type, modified by | command |
| `aws-secretsmanager` | `ListSecrets` | `secretsmanager:ListSecrets` | last changed, last rotated, next rotation, rotation on, tags | command; `provider`: `RotateSecret` |
| `azure-keyvault` | `GET /secrets` (secret list) | *Key Vault Reader* on the vault | updated, expires, enabled, content type, tags | command |
| `gcp-secretmanager` | `secrets.list`, `versions.list` | `roles/secretmanager.viewer` | versions, rotation schedule, expiry | command |

`StoreEntry` gains optional `Expires`, `Enabled`, `RotationEnabled`, `LastRotated` and `NextRotation`, filled where the store keeps them.

**Kubernetes Secrets are not a store type.** RBAC can't grant metadata-only access to `Secret` objects. Asking the API for metadata only changes the response, not what the role may read. Kintsugi already reads `Secret` key names and `ExternalSecret` references from the repository (§1). Once the cluster integration exists (roadmap phase 3), it can read `ExternalSecret` objects in each cluster for their sync status (`SecretSynced`, last refresh). Those hold no values, so the role only needs `get`/`list` on `externalsecrets.external-secrets.io`.

### 5.3 Matching across locations

- Every store entry and every finding carries its **location**. The same name in two locations is two entries.
- **An `ExternalSecret` names its store** (`spec.secretStoreRef`). The repository scan reads `SecretStore` and `ClusterSecretStore` objects too, and maps their provider (AWS region and service, Azure vault URL, OpenBao address and path) to a location. A `remoteRef.key` is then matched only in that location. This needs the repository scan to record `secretStoreRef`, which it doesn't today.
- **Everything else** (env keys, Compose) still matches by name, in every location. A name found in more than one location is shown with all of them.
- **Not declared** is per location: an entry no repository reference could point to.
- **Missing in store** is raised only when no location holds the item. If the `ExternalSecret`'s location is known, only that location counts.

### 5.4 Findings

As §2, plus, where the store keeps the dates:

| Finding | Meaning |
|---|---|
| **Expires soon** / **Expired** | The store's expiry date is within `SECRETS_EXPIRY_WARN_DAYS` (default 30) or past (Key Vault, GCP) |
| **Rotation failed** | The store says rotation is on and the next rotation date is past (Secrets Manager) |

*Rotation due* (`SECRETS_MAX_AGE_DAYS`) uses the store's last rotation date where it has one, else the last change.

### 5.5 API and UI

- **Inventory:** `GET /api/v1/secrets` (viewer) adds `location` to each store source and finding. In place of today's single backend status, it returns `locations[]`: name, type, where, reachable, entry count, last listed and any warning.
- **Locations at the top of the page:** the Configs & Secrets page lists the locations at the top, where today's one store is, in **the user's own order**. *Reorder* (up and down, or drag, as the dashboard's *Customize*) saves it with `PUT /api/v1/me/secret-locations` (any signed-in user, their own order only). The order is stored per user, in the same way as dashboard cards. New locations go at the end, and a deleted location drops out. With no saved order, locations show in the admin's order.
- **The inventory table** gets a location column and filter, and lists locations in the same order.
- **Settings → Secret locations** (admin) manages locations and credentials (§5.1). *Settings → Integrations* lists each location's status.
- **Caching:** each location is listed and cached on its own (60 seconds, as today). One failing location shows a warning, and the others still show.

### 5.6 Rotation

**Command (every location).** The drawer shows the CLI command for that store, without the value, as today:
- `aws secretsmanager put-secret-value --secret-id … --secret-string file:///dev/stdin`;
- `az keyvault secret set --vault-name … --name … --file /dev/stdin` **[guess: check that `--file` accepts `/dev/stdin`]**;
- `gcloud secrets versions add … --data-file=-`.

**Rotate now (locations with `rotate: provider`).** Kintsugi asks the store to rotate the secret itself: Secrets Manager with rotation configured, or OpenBao database static roles. No value is sent or received.

**The flow.** With approval on (the default):

```mermaid
sequenceDiagram
    actor R as Requester (operator)
    actor A as Approver (another operator or admin)
    participant K as Kintsugi
    participant S as Store
    R->>K: Rotate now → warning → confirm (fresh code)
    K->>K: rotation request: pending (audit)
    K-->>A: shown under Configs & Secrets → Rotation requests
    A->>K: Approve → same warning → confirm (fresh code)
    K->>S: start rotation (location's identity, no value)
    S-->>K: request ID, result
    K->>K: request: started → done / failed (audit)
```

- **Warning, always.** Before confirming, the requester sees what will happen, whether or not approval is on. The approver sees the same warning.
  - It names the location, the secret and the store's rotation setup (function or role, last rotation).
  - It says rotation replaces the secret, and that services not set up to pick up the new value can fail until they do.
- **Confirming who you are.** Both people confirm each time with step-up:
  - an account with an authenticator enters a fresh code;
  - an account without one enters its password;
  - an SSO-only account, which has no password in Kintsugi, signs in again through its identity provider and comes back to the action. **[guess: with `prompt=login`, which Authentik and Entra should support; check both]**

  This is stricter than today's step-up for user administration, which lets an SSO-only user act within 10 minutes of signing in. A rotation always needs the fresh sign-in.
- **Approval rules** (server-side, not only in the UI):
  - The approver must be an operator or admin, and not the requester.
  - Each secret can have only one open request.
  - A request expires after 24 hours **[proposal]**.
  - The approver can reject it, with a reason.
  - The request is checked again when approved: is the location still set to `rotate: provider`, and does the store still say rotation is set up?
- **Approval setting.** In *Settings → Secret locations* (admin), *Require a second approver for rotations* is on by default.
  - Turning it off asks for the admin's step-up, is written to the audit log, and shows on the Configs & Secrets page ("Rotations need no second approver").
  - With it off, the requester's confirmation starts the rotation at once.
  - A deployment can pin it on with `SECRETS_ROTATION_APPROVAL=required`, so the setting can't be turned off from the portal. Add that variable to `portal/.env.example`.
- **API:** rotation requests are stored in the `secret_rotation_requests` table, with status pending, approved, rejected, expired, started, done or failed.
  - `POST /api/v1/secrets/rotations`, with `{location, path, confirm}` (operator). With approval on, it creates a request. With it off, it creates the request and starts the rotation.
  - `GET /api/v1/secrets/rotations` (operator): open and recent requests.
  - `POST /api/v1/secrets/rotations/{id}/approve`, with `{confirm}` (operator, not the requester).
  - `POST /api/v1/secrets/rotations/{id}/reject`, with `{reason}` (operator).
- **Audit:** every step is written to the audit log (requested, approved, rejected, expired, started, done, failed) with the location, path, both users and the store's request ID. Never a value.
- **Permission** for the location's identity is only the rotate action:
  - Secrets Manager: `secretsmanager:RotateSecret` on the prefix, plus whatever the provider requires to run the rotation function **[guess]**.
  - OpenBao: `update` on `database/rotate-role/<prefix>*`.

### 5.7 Build order

Each step is one pull request, with fake-API tests, `portal/.env.example`, `portal/README.md` and this section updated. Real-cloud checks are batched.

1. **Locations:**
   - `SECRETS_LOCATIONS_FILE`, with today's two stores as locations;
   - `location` in the API and UI;
   - per-location status and caching;
   - each user's location order;
   - `secretStoreRef` in the repository scan.
2. **Settings → Secret locations:** add, edit and remove locations with the provider's own identity, OpenBao-issued credentials or a token file, plus the reader setup for each.
3. **AWS Secrets Manager** (read, command).
4. **Azure Key Vault** (read, command).
5. **Rotate now:** requests, a second approver, step-up for both people (including the fresh SSO sign-in), the approval setting, for Secrets Manager and OpenBao database static roles.
6. **Entered credentials,** once app-level encryption exists (cloud-hosting phase 1).
7. **GCP Secret Manager**, if wanted.
8. **External Secrets Operator sync status**, after the cluster integration (roadmap phase 3).
9. **Certificates from the repository and the stores** (§5.8): `Certificate` declarations, and Key Vault and ACM certificates in their locations.
10. **Served certificates** (§5.8), opt-in.
11. **cert-manager status from clusters** (§5.8), with step 8.

### 5.8 Certificates

Certificates expire like secrets, and fail as badly. Kintsugi tracks their **dates and renewal state, never private keys**, using the same locations (§5.1) where a store holds certificates.

**Where they come from** (**[guess]** for every permission until its pull request checks the provider docs):

| Source | What Kintsugi reads | Least permission | Needs |
|---|---|---|---|
| **Repository:** cert-manager `Certificate` declarations | Which certificates should exist: name, namespace, DNS names, issuer, `secretName` (the Secret's name only) | None (repository scan) | Extending the scan, which doesn't read `Certificate` objects today |
| **Azure Key Vault** (`azure-keyvault` location) | Certificate list: expiry, not before, enabled, issuer, auto-renew policy | *Key Vault Reader*, the same role as for secrets | §5.7 step 4 |
| **AWS Certificate Manager** (new type `aws-acm`) | Domain, expiry, status, renewal eligibility and status, what uses it | `acm:ListCertificates`, `acm:DescribeCertificate` | A location per region |
| **GCP Certificate Manager** (new type `gcp-certificatemanager`) | Domains, expiry, managed or self-managed | `certificatemanager.certs.list` (viewer role) | If GCP is wanted (step 7) |
| **OpenBao PKI** (`openbao` location with a PKI mount) | Issued certificates' serials and expiry. Certificates are public; keys aren't stored by OpenBao after issue | `list` on `<pki>/certs`, `read` on `<pki>/cert/*` | |
| **Clusters:** cert-manager `Certificate` objects | `status.notAfter`, `status.renewalTime`, the `Ready` condition and its message | `get`, `list` on `certificates.cert-manager.io`. **Not** on `Secret`, where the keys are | The cluster integration (roadmap phase 3) |
| **Served:** what a TLS endpoint presents | Subject, issuer, DNS names, expiry, chain | None: a TLS handshake | Opt-in (below) |

**Served certificates.** Kintsugi collects hostnames from the repository: `Gateway` listeners, `HTTPRoute` `hostnames`, `Ingress` `tls.hosts`, and cert-manager DNS names. For each hostname, it connects to port 443 and reads the certificate the server presents. This catches what the other sources can't: a certificate that was renewed but never loaded, or a hostname served by the wrong certificate.
- **Off by default:** `CERTIFICATES_PROBE=true` turns it on (add it to `portal/.env.example`). Turning it on means the portal makes outgoing connections.
- **Handshake only:** no HTTP request is sent, and it uses SNI with the hostname. Each check has a short timeout, at most once an hour per hostname.
- **Only names Kintsugi already has:** hostnames from the repository and from `CERTIFICATES_PROBE_HOSTS` (an optional extra list), never from user input in the API. A deployment can block private addresses with `CERTIFICATES_PROBE_PUBLIC_ONLY=true`.

**Matching.** A certificate is one item, matched across sources by its cert-manager name and namespace, its store name, or its DNS names. So a declared `Certificate`, its status in the cluster, the copy in Key Vault and what `shop.example.org` serves show as one row with all its sources.

**Findings:**

| Finding | Meaning |
|---|---|
| **Expires soon** / **Expired** | Earliest expiry across the item's sources is within `CERTIFICATES_EXPIRY_WARN_DAYS` (default 21) or past |
| **Renewal failed** | cert-manager's `Ready` is false, or `renewalTime` is past and the certificate wasn't renewed; ACM's renewal status is failed |
| **Served certificate is stale** | The served certificate expires earlier than the stored or issued one: it was renewed but not loaded |
| **Hostname not covered** | A hostname is served by a certificate whose DNS names don't include it |
| **Declared, not issued** | A `Certificate` in the repository has no matching certificate in any cluster or store |

**API and UI.** `GET /api/v1/certificates` (viewer) returns the items, their sources and findings. Configs & Secrets gets a *Certificates* tab, with the same location order (§5.5). The Overview can show a *Certificates expiring (30d)* card.

**Renewing.** Certificates usually renew themselves (cert-manager, ACM managed certificates, Key Vault auto-renew), so Kintsugi shows when they will, and flags when they didn't.
- **Renew now** starts with a command: `cmctl renew -n <namespace> <name>`, or the store's CLI.
- **Starting it from the portal** would reuse §5.6: a request, a second approver, step-up for both people and the audit log. It would also need `patch` on `certificates/status` in the cluster. It isn't planned until the cluster integration exists.
