# 004 Kintsugi reads several secret stores at once, and rotates only through the store's own mechanism, with a second approver

## Status

Decided (2026-12-10): option C, amended by the owner (see *Decision*). Extends the decisions in [`secrets-inventory.md`](../design/secrets-inventory.md) (2026-11-24): one store per portal, metadata only, no rotation in the portal. It replaces the first and narrows the third. The file name keeps the title it was drafted under. Design: [`secrets-inventory.md` §5](../design/secrets-inventory.md#5-several-locations-planned-decision-004).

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

**Option C, amended by the owner.** It's the only option that gives a real "rotate" button without Kintsugi holding values or broad write access. A store that can't rotate on its own keeps B's command.

- **Locations.** The portal reads a list of named locations, each a store type, where it is (region, vault, address), a prefix and how to get credentials. Admins manage them in *Settings*. A deployment can also list them in a file, kept in Git; those show in *Settings* read-only. `SECRETS_BACKEND` keeps working as a single location, so existing setups don't change.
- **Order is each user's.** The Configs & Secrets page lists the locations at the top, in the order each user chooses. The order is kept per user, as dashboard cards are. Locations start in the order an admin set.
- **Credentials, either way.** Each location uses one of these:
  - **The provider's own identity** where the portal runs: an AWS role or profile, Azure workload or managed identity, GCP application default credentials.
  - **Short-lived cloud credentials from OpenBao's AWS and Azure engines**, with Kintsugi set up as a `baosetup -consumer`.
  - **A credential an admin enters in *Settings*:** an access key, a client secret or a token.
    - It's write-only: never shown again or sent to the browser.
    - It's encrypted at rest with the same app-level encryption the cloud-hosting design plans for authenticator secrets.
    - It isn't offered until that encryption exists.

  *Settings* also shows, for each location, the least-privilege setup to create its reader identity: the IAM policy, the role assignment command, the OpenBao policy. Kintsugi doesn't create cloud identities itself, which would need admin rights in the cloud.
- **Kubernetes Secrets aren't a location.** Kintsugi can't read them without being able to read values. It follows each `ExternalSecret` to the store it names instead, and, once the cluster integration exists, reads External Secrets Operator's sync status (the `ExternalSecret` objects, which hold no values).
- **Rotation (C)** is per location and off by default. It never carries a value.
- **A second person approves each rotation by default.** An operator *requests* a rotation, and a different operator or admin *approves* it before Kintsugi starts it. The requester can't approve their own request. Admins can turn approval off in *Settings*, for teams of one; that change is confirmed and written to the audit log like the rotation itself.
- **Both people confirm who they are, after a clear warning.** Whether or not approval is on, the requester sees a warning that rotation replaces the secret, and that services not set up to pick up the new value can fail. They confirm with a fresh authenticator code. The approver sees the same warning and confirms with their own code.
  - **No authenticator:** an account without one confirms with its password.
  - **SSO-only accounts** have no password in Kintsugi. They sign in again through their identity provider.
- **Every step is written to the audit log:** request, approval or rejection, start, and the store's result. Each entry has the location, path and the store's request ID.

## Consequences

- **Better:**
  - One page shows every secret across stores, with real rotation dates where the store keeps them: Secrets Manager's last and next rotation, Key Vault's expiry.
  - Secrets in other stores stop showing as *Missing in store*.
  - A rotation needs two people by default, so neither a single compromised account nor one person's mistake can start one.
- **Worse:**
  - Kintsugi holds an identity in every store it reads, so it can see the names and dates of every secret on the platform. Names can be sensitive (they reveal what exists), so the read identities need the same care as the portal's other credentials.
  - Where rotation is turned on, the portal gets one write permission in that location. A compromised portal could start rotations, which can break services whose rotation isn't set up well, but it couldn't read or choose values.
  - Credentials entered in *Settings* put long-lived keys in Kintsugi's database, encrypted. The provider's own identity, or OpenBao-issued credentials, avoid that and are recommended in *Settings*.
- **Next:** the build order in the design (§5.7).
  - Each new store is its own pull request. It starts by checking the store's permissions and API calls against the provider docs, and tests against a fake API. Real-cloud checks are batched.
  - Credentials entered in *Settings* wait for app-level encryption (cloud-hosting design, phase 1).
- **Undo:**
  - Remove the extra locations.
  - The rotation permission can be removed from a store without changing Kintsugi.
  - Turning approval off is a setting.

## Input

On 2026-12-10 the owner asked: "is it possible to track multiple configs and secret locations with Kintsugi? for example, giving a read-only and rotate feature similar to what it does for openbao for Azure Key Vault, AWS Secrets Manager, Kubernetes secrets, etc.?", then asked for a design update and this record.

The draft asked four questions. The owner answered them the same day, before the record was merged:

1. **Rotation:** "Option C, with the amendment that pushing a rotation from Kintsugi requires a secondary approver by default. You cannot push a rotation without someone else approving the rotation. This should be a setting that can be turned off for teams which may not have more than one person."
2. **Store order:** "Stores can be listed in whichever order the user prefers. Currently the store is listed towards the top of the Configs & Secrets page. We can just add a function that allows us to edit the store order for a user's context." The question was about the order to *build* store types in. The owner answered about the order they're *shown* in, so the build order stays as proposed in the design (§5.7).
3. **Confirmation:** "Yes, it should ask for a fresh authenticator code (or password if MFA is not enforced). It should also give a clear warning to the user regardless of whether secondary approval is necessary. When secondary approval is required, the approver must also enter their authenticator code (or password if MFA is not enforced)."
4. **Credentials:** "Capability for either depending on how the Kintsugi portal has been setup. Perhaps giving an option to provision cloud credentials in the Admin settings."

**[guess]** Three readings of those answers:
- "Password if MFA is not enforced" doesn't cover SSO-only accounts, which have no password in Kintsugi. They sign in again through their identity provider instead.
- "Provision cloud credentials in the Admin settings" is read as: choosing each location's credential source, entering a credential where one is needed, and showing the setup for its reader identity. It doesn't mean Kintsugi creating cloud identities.
- Who may approve (an operator or admin other than the requester) wasn't specified.

The owner also asked whether certificate expiry can be tracked with the same findings, and asked for it to be added to the design ([`secrets-inventory.md` §5.8](../design/secrets-inventory.md#58-certificates)). Certificates use the same locations, read dates only and never private keys, and any renewal started from the portal follows this record's rotation rules.

**[guess]** "Similar to what it does for openbao" is read as today's behaviour: metadata-only reads, and *Rotate* showing a command. Kintsugi doesn't rotate OpenBao secrets itself.
