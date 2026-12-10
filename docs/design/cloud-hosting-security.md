# Design: Cloud hosting and data security

**Status:** draft, nothing built yet · **Owner:** portal + infra · **Last updated:** 2026-12-10

How the portal runs in the cloud at close to $0 a month, and who can write to its database. The public demo isn't hosted here: since decision record [002](../decisions/002-the-public-demo-is-a-static-site-built-from-synthetic-and-public-data.md) it's a static site built from synthetic data ([design](delivery-data-and-public-demo.md)).

## Decisions so far

| Question | Decision |
|---|---|
| Cloud | **GCP**. Its free tier never expires, Cloud Run scales to zero, and reaching the database privately needs no NAT gateway |
| API and workers | **Cloud Run** service (scales to zero) and **Cloud Run Jobs** for workers, all from the existing portal image |
| Database | **PostgreSQL 17 on an Always Free `e2-micro` VM** (`us-west1`, `us-central1` or `us-east1`), the only part that runs all the time. Cloud SQL `db-f1-micro` (~$10/month) is the fallback if running Postgres ourselves becomes a burden: only `DATABASE_URL` changes |
| Scheduled work | **Cloud Scheduler** starts Cloud Run Jobs. The in-process maintenance ticker is replaced |
| Job queue | A `jobs` table in Postgres (`FOR UPDATE SKIP LOCKED`). No Pub/Sub |
| Demo | **Not part of this setup.** A static site built from synthetic data, with no access to anything here (decision [002](../decisions/002-the-public-demo-is-a-static-site-built-from-synthetic-and-public-data.md), 2026-12-10). The masked copy of the real database this doc used to describe was dropped |
| Who writes to the real database | Only the portal's own service accounts, each with its own database role. People make changes through the portal's roles (viewer / operator / admin), where every change is audited |

The choice of cloud and database, the options compared (AWS, Azure, Cloud SQL, document databases) and their costs are in decision record [001](../decisions/001-host-the-portal-on-gcp-cloud-run-with-postgres-on-a-free-vm.md), still a **Draft**. This doc covers how it's built and secured, and assumes that record is accepted.

---

## 1. Architecture

```
                  ┌──────────────── scales to zero ────────────────┐
browser / CLI ──▶ │ Cloud Run "kintsugi"   (portal: API + UI)       │──┐ start job
                  └────────────────────────────────────────────────┘  │ (one job only)
                                                                      ▼
                  ┌──────────────── runs, then exits ──────────────────┐
                  │ job "worker"       portal worker --job <id>        │
Cloud Scheduler ─▶│ job "maintenance"  portal maintenance  (10 min)    │
deploy pipeline ─▶│ job "migrate"      portal migrate                  │
                  └────────────────────────────────────────────────────┘
                                         │ private IP, TLS
                                         ▼
                  ┌──────────────── always on (free tier) ─────────────┐
                  │ e2-micro VM: Postgres 17 (Docker)                   │
                  │   database: kintsugi                                │
                  │   nightly pg_dump (encrypted) ──▶ Cloud Storage     │
                  └─────────────────────────────────────────────────────┘
```

All the commands live in one binary (`portal/cmd/server`) as subcommands: `serve` (the default), `migrate`, `maintenance` and `worker`. They are built into one image from the existing `portal/Dockerfile`.

### 1.1 Requests and jobs

- Work that finishes in under ~20 s runs inside the request.
- Longer work inserts a `jobs` row (`id, kind, payload, status, result, created_by, created_at, started_at, finished_at`). It then starts the `worker` job through the Cloud Run Admin API and returns `202` with the job id. The UI checks `GET /api/v1/jobs/{id}` for progress.
- The worker claims its row with `SELECT … FOR UPDATE SKIP LOCKED`. If the same job is started twice, the second start does nothing. Every state change is written to the audit log.
- The portal's service account may only start the `worker` job (`run.jobs.runWithOverrides` granted on that job, not on the project).

### 1.2 Cold starts

The first request after an idle period waits for Cloud Run to start an instance (about a second for this static Go binary, plus pulling the image). **[guess: not measured yet]** The database never pauses, so sign-in doesn't wait for it too.

### 1.3 When a part is down

| Part down | What happens |
|---|---|
| Postgres VM | `serve` answers `503` with a plain "database unavailable" page and logs each failure. No sign-in works, because sessions and rate limits live in the database: it **fails closed**, never falls back to in-memory state. `/healthz` reports it, and a Cloud Monitoring uptime check alerts. |
| Starting the worker job fails | The `jobs` row stays `queued`. The request returns `503` with the job id, and the failure goes to the log and the audit log. The next `maintenance` run starts the worker again for jobs queued more than 5 minutes ago. |
| Worker crashes mid-job | Its row stays `running` past the job kind's time limit. `maintenance` marks it `failed` (no automatic retry, so a half-applied change isn't repeated) and the UI shows the failure. |
| `maintenance` doesn't run | Expired sessions are still refused at sign-in (they are checked on every request); only cleanup is delayed. An alert fires if no run is recorded for 1 hour. |
| Secret Manager | A service that can't read its database password at startup exits with an error; Cloud Run keeps serving from instances already running. |

---

## 2. Network

```
┌──────────────────────── VPC "kintsugi", default deny ────────────────────────┐
│ subnet run-portal  10.10.1.0/24 ◀── Cloud Run "kintsugi" (Direct VPC egress)  │
│ subnet run-jobs    10.10.3.0/24 ◀── Cloud Run Jobs                            │
│ subnet data        10.10.9.0/24 ─── e2-micro VM (Postgres on private IP only) │
└───────────────────────────────────────────────────────────────────────────────┘
```

| Rule | Detail |
|---|---|
| Postgres ingress | TCP 5432 to the VM, **only** from the two Cloud Run subnets |
| SSH | TCP 22 only from Identity-Aware Proxy (`35.235.240.0/20`), with OS Login and 2-step verification. No SSH keys in instance metadata |
| Everything else inbound | Denied (the default) |
| Postgres listens on | The VM's private IP (`listen_addresses`), never `0.0.0.0` |
| Cloud Run egress | `private-ranges-only`: database traffic goes through the VPC, OIDC and Google APIs go directly. No Cloud NAT is needed |
| VM egress | Needed only for OS and image updates. Whether the VM keeps its free external IP for this is open question 1 |

The portal and the jobs each have their own subnet, so `pg_hba.conf` can tie each database role to its source range (§3.2). A leaked job password can't be used from the portal's subnet, and the database rejects every role from any other range.

### 2.1 TLS

- Postgres uses `ssl = on` with a server certificate from a small private CA. The CA certificate is stored in Secret Manager.
- Every client connects with `sslmode=verify-full` and `sslrootcert` set to that CA, so traffic inside the VPC is encrypted and the server's identity is checked.

---

## 3. Who can write

### 3.1 Database roles

| Role | Login | Can do | Used by |
|---|---|---|---|
| `kintsugi_owner` | yes | Owns all tables. Creates and changes the schema | The `migrate` job only, at deploy time |
| `kintsugi_app` | yes | `SELECT, INSERT, UPDATE, DELETE` on all tables, **except `audit_logs`: `SELECT, INSERT` only** | Cloud Run "kintsugi" |
| `kintsugi_maint` | yes | `DELETE` on `sessions`, `oidc_login_states`, `audit_runs`, `fleet_snapshots`. Clears expired generation contents | The `maintenance` job |
| `kintsugi_worker` | yes | The tables its job kinds touch, plus `jobs` and `INSERT` on `audit_logs` | The `worker` job |
| `postgres` | local socket only | Superuser | Emergency work over IAP SSH |

Hardening, all applied by a bootstrap SQL script run once as `postgres`, with the grants kept in a migration so new tables get them:

- `REVOKE ALL ON SCHEMA public FROM PUBLIC;` and `REVOKE CONNECT ON DATABASE kintsugi FROM PUBLIC;`.
- `ALTER DEFAULT PRIVILEGES FOR ROLE kintsugi_owner …` so tables created by later migrations get the same grants. Any exception, such as an append-only table, is written in that migration.
- **The audit log is append-only.** The code never updates or deletes `audit_logs` rows (checked 2026-12-03), so the app loses nothing. `AUDIT_RETENTION_DAYS` prunes `audit_runs` and `fleet_snapshots`, not `audit_logs`.
- `password_encryption = scram-sha-256`. Each role has its own random password in Secret Manager, readable only by the service account that uses it.
- Set `statement_timeout` and `idle_in_transaction_session_timeout` on the app roles, and a `CONNECTION LIMIT` per role, so one runaway client can't use up the small server.

### 3.2 `pg_hba.conf`

```
# TYPE   DATABASE       USER             ADDRESS         METHOD
local    all            postgres                         peer
hostssl  kintsugi       kintsugi_app     10.10.1.0/24    scram-sha-256
hostssl  kintsugi       kintsugi_owner   10.10.3.0/24    scram-sha-256
hostssl  kintsugi       kintsugi_maint   10.10.3.0/24    scram-sha-256
hostssl  kintsugi       kintsugi_worker  10.10.3.0/24    scram-sha-256
host     all            all              0.0.0.0/0       reject
```

### 3.3 People

- Day to day, nobody holds credentials for the real database. All changes go through the portal, so they are checked against the portal role and written to the audit log.
- For emergency access, an admin connects over IAP SSH to the VM and runs `psql` as `postgres` on the local socket. OS Login records the session in Cloud Audit Logs. Afterwards, write a manual audit-log entry describing what was done (§7, item 5).

### 3.4 Changes the portal needs

The portal currently runs migrations inside `db.Open` (`portal/internal/db/store.go:56`) with a single `DATABASE_URL`, so it has to own the schema. That changes to:

| Setting | Used by | Role |
|---|---|---|
| `DATABASE_URL` | `serve`, `worker`, `maintenance` | `kintsugi_app` / `kintsugi_worker` / `kintsugi_maint` |
| `MIGRATE_DATABASE_URL` | `migrate` | `kintsugi_owner` |
| `DB_MIGRATE_ON_START` | `serve` | `true` in development (today's behaviour), `false` in the cloud |
| `DB_MAX_CONNS` | all | Pool size per instance (default 4; the e2-micro is set to `max_connections = 40`) |

---

## 4. Demo data

Dropped on 2026-12-10. The public demo is a static site built from synthetic data and public infra-nexus scans, with no path to this database: decision record [002](../decisions/002-the-public-demo-is-a-static-site-built-from-synthetic-and-public-data.md) says why, and [delivery-data-and-public-demo.md](delivery-data-and-public-demo.md) §5 how. The masking views, export role, `kintsugi_demo` database, leak check and nightly refresh this section described are not needed. The section number is kept so links to §5–§7 stay valid.

---

## 5. Data at rest

- **TOTP secrets are stored unencrypted today** (`users.totp_secret`, `user_invites.pending_totp_secret`). Before the database leaves this machine, encrypt them in the app with AES-256-GCM. The key comes from Secret Manager (`TOTP_ENCRYPTION_KEY`), with a key id stored next to each value so the key can be rotated. A migration encrypts existing rows.
- The VM disk uses Google's default encryption. A customer-managed key (Cloud KMS, a few cents a month) is optional.
- **Backups:** a nightly `pg_dump -Fc` of `kintsugi` only, encrypted with `age` before upload, stored in a bucket that only the backup job can write to and only an admin can read. Keep 30 days with a retention policy. Do a test restore into a scratch database once a month (the result goes into the audit log).
- Secrets never reach logs or the UI: unchanged from `CLAUDE.md`.

---

## 6. Phases

| Phase | Work | Depends on |
|---|---|---|
| 1. Portal changes | TOTP encryption (§5); subcommands `migrate` / `maintenance`; `MIGRATE_DATABASE_URL`, `DB_MIGRATE_ON_START`, `DB_MAX_CONNS`; rate limiters moved into Postgres; Docker and host features turn off when not configured | — |
| 2. Roles | Bootstrap SQL for the roles and `pg_hba.conf`; grants migration; tests proving `kintsugi_app` can't `UPDATE`/`DELETE` `audit_logs` or run DDL | 1 |
| 3. Infrastructure | Terraform in `infra/` (GCP): VPC and subnets, firewall, e2-micro + Postgres, Secret Manager, Cloud Run service and jobs, Cloud Scheduler, backup bucket, a $1 budget alert | 2 |
| 4. Jobs | `jobs` table, `worker` subcommand, `/api/v1/jobs/{id}`, starting jobs from the portal | 3 |

Every new setting goes into `portal/.env.example` in the same change, as `CLAUDE.md` requires.

---

## 7. Open questions

0. **Accept decision record [001](../decisions/001-host-the-portal-on-gcp-cloud-run-with-postgres-on-a-free-vm.md)?** Nothing in §6 starts before it's decided.
1. **VM egress for updates:** keep the free external IP (no inbound traffic allowed, only outbound), or remove it and pay for Cloud NAT (~$1–2/month at this traffic **[guess]**)? Proposed: keep it, with ingress denied.
2. **Which region:** `us-west1`, `us-central1` or `us-east1` (only these are in the free tier). Cloud Run should run in the same region.
3. ~~**Demo roles**~~ Moot: the demo is static (decision 002); its role switcher is in the [demo design](delivery-data-and-public-demo.md#54-in-the-browser-the-demo-layer).
4. ~~**Who may see the demo**~~ Answered 2026-12-10: public (decision 002).
5. **Manual audit entries for emergency database access:** a `portal audit note` CLI command, or a form for admins in the portal?
6. ~~**Demo domain**~~ Moved to the [demo design](delivery-data-and-public-demo.md#8-open-questions), open question 2.
