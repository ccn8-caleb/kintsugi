# 004 Kintsugi reads several secret stores at once, and rotates only through the store's own mechanism

## Status

Draft (2026-12-10). Extends the decisions in [`secrets-inventory.md`](../design/secrets-inventory.md) (2026-11-24): one store per portal, metadata only, no rotation in the portal. If decided, it replaces the first and narrows the third. Design: [`secrets-inventory.md` §5](../design/secrets-inventory.md#5-several-locations-planned-decision-004).

## Context

The Configs & Secrets page compares what the repository declares, what running containers use, and what **one** secret store holds: AWS SSM Parameter Store or OpenBao, chosen with `SECRETS_BACKEND`. It reads metadata only (names, versions, change times), never values. It never writes to the store. *Rotate* shows the CLI command for the store (`aws ssm put-parameter …`, `bao kv patch …`), and the operator types the value in their own terminal.

Real platforms keep secrets in more than one place: OpenBao for the home host, AWS Secrets Manager or SSM for AWS workloads, Azure Key Vault for Azure ones, Kubernetes Secrets synced by External Secrets Operator in each cluster. infra-nexus already uses external-secrets on workload identity (infra-nexus#32), so its clusters read cloud stores directly. With one store, Kintsugi reports every secret held anywhere else as *Missing in store*, and can't say when it was last rotated.

The owner asked (2026-12-10) whether Kintsugi can track several config and secret locations, "giving a read-only and rotate feature similar to what it does for openbao", naming Azure Key Vault, AWS Secrets Manager and Kubernetes Secrets.

Constraints:

- **Security first** (`CLAUDE.md`): Kintsugi is an operator console. Each part gets the least access it needs, every change an operator makes goes to the audit log, and secret values never reach the UI, logs or repository.
- **Read-only access has to exist.** Each store must be able to grant "list and describe, not read values", or Kintsugi shouldn't connect to it.
- **Settings come from the environment** and are documented in `portal/.env.example`.

## Criteria

- **No values:** Kintsugi can't read a secret value, in any store, even if the portal is compromised.
- **Least privilege:** the permission Kintsugi is given in each store is the narrowest that store offers, checked against the provider's documentation and the actual API calls.
- **Useful rotation:** an operator can see what is due and act on it without leaving the portal more than needed.
- **Partial failure:** one unreachable store doesn't hide the others.
- **Undo:** going back to one store is a configuration change, not a migration.

## Options

**A. Keep one store.** Nothing to build. Secrets held elsewhere stay invisible or show as missing. Fails *useful rotation* for most of a multi-cloud platform.

**B. Several stores, read-only; rotation stays a CLI command.** Every store Kintsugi can list without values becomes a **location**. *Rotate* shows the right command for that location (`aws secretsmanager put-secret-value`, `az keyvault secret set`, `bao kv patch`…). Kintsugi never writes. Meets *no values* and *least privilege*. Rotation still means a terminal.

**C. B, plus starting the store's own rotation (recommended).** Where a store can rotate a secret by itself (it generates the new value and updates the target), an operator can start that rotation from the portal: AWS Secrets Manager's `RotateSecret` for a secret with rotation set up, OpenBao's database engine `rotate-role` for a static role **[guess: confirm each before building]**. Kintsugi sends "rotate this", never a value, and the call is written to the audit log. It needs one write permission per such location, limited to starting rotation. It's off unless a location turns it on. Everything else stays as in B.

**D. B, plus setting values from the portal.** The operator types or generates a new value in the portal, which writes it to the store. Simplest for the operator, but the value passes through Kintsugi, and its identity needs write access to every secret, which makes the portal a target worth attacking. Fails *no values*.

How each store fits B and C **[guess: each checked against provider docs before its pull request]**:

| Store | Read without values | Starts its own rotation |
|---|---|---|
| OpenBao / Vault KV v2 (today) | `list`, `read` on `metadata/` | No (KV); yes for database static roles |
| AWS SSM Parameter Store (today) | `ssm:DescribeParameters` | No |
| AWS Secrets Manager | `secretsmanager:ListSecrets` (also returns rotation dates and whether rotation is on) | Yes: `RotateSecret`, when rotation is configured |
| Azure Key Vault | *Key Vault Reader* role (metadata, no values) | No for secrets (only keys and certificates) |
| GCP Secret Manager | `roles/secretmanager.viewer` | No: it only sends a Pub/Sub message on a schedule |
| Kubernetes Secrets | **No.** RBAC `list` on secrets returns their values, and asking for metadata only doesn't change what the role may read | No |

## Decision

**Proposed: option C.** It's the only option that gives a real "rotate" button without Kintsugi holding values or broad write access. A store that can't rotate on its own keeps B's command. Not final until the owner decides; the questions below are the owner's.

- **Locations.** The portal reads a list of named locations, each a store type, where it is (region, vault, address), a prefix and how to get credentials. `SECRETS_BACKEND` keeps working as a single location, so existing setups don't change.
- **Credentials** are never in the location list. Each location names a source: the provider's standard chain (AWS profile or role, Azure workload identity or `DefaultAzureCredential`, GCP application default credentials), an OpenBao token file, or short-lived cloud credentials issued by OpenBao's AWS and Azure engines, with Kintsugi set up as a `baosetup -consumer`.
- **Kubernetes Secrets aren't a location.** Kintsugi can't read them without being able to read values. It follows each `ExternalSecret` to the store it names instead, and, once the cluster integration exists, reads External Secrets Operator's sync status (the `ExternalSecret` objects, which hold no values).
- **Rotation (C)** is per location, off by default, for the operator role, written to the audit log with the location, path and the store's request ID, and never with a value.

## Consequences

- **Better:** one page shows every secret across stores, with real rotation dates where the store keeps them (Secrets Manager's last and next rotation, Key Vault's expiry). Secrets in other stores stop showing as *Missing in store*.
- **Worse:** Kintsugi holds an identity in every store it reads, so it can see the names and dates of every secret on the platform. Names can be sensitive (they reveal what exists), so the read identities need the same care as the portal's other credentials. C gives the portal one write permission per location where it's turned on: a compromised portal could start rotations, which can break services whose rotation isn't set up well, but couldn't read or choose values.
- **Next:** see the build order in the design (§5.7). Each new store is its own pull request, starting with checking its permission and API calls against the provider docs, and with a fake API in tests. Real-cloud checks are batched.
- **Undo:** remove the extra locations. The rotation permission can be removed from a store without changing Kintsugi.

**Questions for the owner:**

1. Rotation: C (start the store's own rotation) or B (commands only)?
2. Which stores, in which order? Proposed: several locations with today's stores first, then AWS Secrets Manager, Azure Key Vault and, if wanted, GCP Secret Manager.
3. Should starting a rotation ask for a fresh authenticator code, as a second check?
4. Credentials: the provider's own identity (workload identity, roles), or short-lived credentials from OpenBao's cloud engines?

## Input

On 2026-12-10 the owner asked: "is it possible to track multiple configs and secret locations with Kintsugi? for example, giving a read-only and rotate feature similar to what it does for openbao for Azure Key Vault, AWS Secrets Manager, Kubernetes secrets, etc.?", then asked for a design update and this record.

**[guess]** "Similar to what it does for openbao" is read as today's behaviour: metadata-only reads, and *Rotate* showing a command. Kintsugi doesn't rotate OpenBao secrets itself.
