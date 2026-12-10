# 001 Host the portal on GCP Cloud Run, with Postgres on an Always Free VM

## Status

Draft (2026-12-03).

## Context

The portal runs today on the home Docker host, next to the containers it watches. To be reachable from anywhere, it needs a cloud home. Usage is low and bursty: one or a few operators. (The public demo was another reason until 2026-12-10; it's now a static site that needs none of this: decision [002](002-the-public-demo-is-a-static-site-built-from-synthetic-and-public-data.md).) Paying for an always-on server sized for that is mostly paying for idle time.

The goal is that only the database runs all the time. The API scales to zero between requests, and longer work runs in temporary workers that start, update records and exit.

Constraints:

- **The portal is built on PostgreSQL.** `portal/internal/db` is about 2,100 lines of Go over 17 migrations, using joins, `DISTINCT ON`, `ON CONFLICT`, `jsonb` and transactions. A planned job queue would use `FOR UPDATE SKIP LOCKED`.
- **It ships as one container image** (`portal/Dockerfile`, a static Go binary with the UI embedded).
- **It's an operator console**, so the security rules in `CLAUDE.md` apply: least access for every part, an audit log for every change, and no secrets in the UI, logs or repository.
- **Some features read the local host** (Docker socket, `/proc`, disk usage). They have nothing to read in the cloud.

## Criteria

- Monthly cost at this usage, ideally close to $0.
- Keeps Postgres: no rewrite of the database layer.
- Runs the existing image unchanged.
- No slow first request because the database is waking up (sign-in reads the database).
- The database can be reached privately, without paying for a NAT gateway.
- Little to run for one maintainer.
- Easy to undo: moving to another host only changes `DATABASE_URL` and where the image runs.

## Options

Prices are rough, from memory and third-party comparison sites in December 2026. **[guess: not checked against the providers' pricing pages]**

**A. GCP: Cloud Run + Postgres on an Always Free `e2-micro` VM (recommended).** Cloud Run scales the image to zero and runs workers as Cloud Run Jobs; Cloud Scheduler covers the maintenance ticker. The free tier includes one `e2-micro` VM and a 30 GB disk in `us-west1`, `us-central1` or `us-east1`, with no end date. **[guess: from Google's free-tier page; third-party sources disagree on whether the external IP is always free]** Cloud Run reaches the VM over a private address without Cloud NAT. About **$0/month**. The cost is running Postgres ourselves: updates, backups and restores.

**B. GCP: Cloud Run + Cloud SQL `db-f1-micro`.** The same compute, with managed Postgres. About **$9–10/month**. Shared-core tiers have no SLA. This is the fallback if option A takes too much looking after.

**C. AWS: Lambda (with Lambda Web Adapter) + Aurora Serverless v2 at a minimum of 0 capacity.** The only managed Postgres that pauses to near $0, but the first query after a pause takes about 15 s. A Lambda inside a VPC needs a NAT gateway (~$32+/month) or VPC endpoints (~$7 each per AZ) to reach OIDC providers and SSM. The AWS free tier is now credits for new accounts, not a permanent allowance. **[guess]**

**D. Azure: Container Apps + Flexible Server B1ms.** Runs the image unchanged and scales to zero; Container Apps Jobs fit the worker. Azure has no Postgres that scales to zero: a stopped Flexible Server restarts itself after 7 days. Free for 12 months on a new account, then about **$13–17/month**. Neon's Azure integration was retired in January 2026.

**E. A document database (DynamoDB, Cosmos DB, Firestore).** Close to $0, but needs a rewrite of the whole database layer and makes the audit log harder to query. Rejected.

## Decision

Option A, with option B as the documented fallback. It is the only option that costs about $0 for as long as we use it, keeps every line of the database layer, has no wake-up delay, and needs no NAT gateway. Running Postgres ourselves is the price; the backup, restore test and update work is set out in [the design doc](../design/cloud-hosting-security.md#5-data-at-rest).

## Consequences

- **Better:** no monthly bill at current usage; the portal can be reached without exposing the home network.
- **Worse:** we own Postgres operations on a 1 GB, shared-CPU VM with a non-SSD disk, and must keep up with OS and Postgres updates. Free-tier terms can change.
- **Next:** the portal changes, database roles, Terraform and worker jobs described in [docs/design/cloud-hosting-security.md](../design/cloud-hosting-security.md), in the order of its §6.
- **Undo:** the database can move to Cloud SQL (option B) or any other Postgres with `pg_dump`/`pg_restore` and a new `DATABASE_URL`. The image runs on any container platform.
