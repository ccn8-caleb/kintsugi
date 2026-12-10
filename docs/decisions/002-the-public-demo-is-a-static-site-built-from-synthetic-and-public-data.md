# 002 The public demo is a static site, built from synthetic data and public infra-nexus data

## Status

Decided (2026-12-10). Replaces the demo part of the [cloud hosting design](../design/cloud-hosting-security.md) (its former §4 and phase 5), which assumed decision [001](001-host-the-portal-on-gcp-cloud-run-with-postgres-on-a-free-vm.md).

## Context

Kintsugi needs a public demo: a link that shows the portal working, with data that looks real, to anyone, at no risk to the real portal.

The plan until now was a second, live portal on Cloud Run (`KINTSUGI_DEMO_MODE`), reading a `kintsugi_demo` database rebuilt every night from a **masked copy of the real one**. Masking happened inside the real database (HMAC-masked views readable by an export role only), and a leak check compared the result with a list of real values before it went live. That needs the whole cloud setup of decision 001 first, and it keeps a path from the real records to a public site. Every new column is a possible leak that a view allowlist and a leak check must catch.

Two things changed:

- build-helpers (`bh run` reports) and infra-nexus (modules, environments, Flux clusters) now produce data that Kintsugi can analyse, and **infra-nexus is public**. Scans of it and the reports from its CI are real data that can be shown as they are.
- The rest of what the demo needs (users, containers, host metrics, costs, secrets metadata) doesn't have to come from anywhere real. It only has to look plausible.

## Criteria

- No path from the real database, hosts or secret store to the public site.
- Cost close to $0, and nothing to run or patch.
- No public write surface: an operator console open to anonymous writes invites spam and abuse.
- Shows the real UI and real API responses, not a mock-up that drifts from the product.
- Doesn't wait on decision 001.

## Options

**A. Live demo with a masked copy of real data** (the previous plan). The most realistic option, but it depends on 001, its masking and leak check must keep up with every migration, and it puts a writable portal on the internet.

**B. Live demo with synthetic data.** A `KINTSUGI_DEMO_MODE` portal on a seeded database: no masking, but still a server and database to run, sign-in to bypass, Docker and host sources to fake, and a public write surface.

**C. Static site with synthetic and public data (chosen).** A build step runs the real portal once against a throwaway database seeded with synthetic data and real scans of infra-nexus. It records the API's responses as files and ships them with the normal UI build to static hosting. In the browser, a small layer answers the UI's API calls from those files. Writes stay in the visitor's browser tab and are gone on reload.

## Decision

Option C. It has no runtime server, database or credentials, so there is nothing to leak at runtime and nothing to attack. The data is synthetic or already public, so no masking or leak check against real values is needed. The responses still come from the real server code, so the demo shows the product as it is. A live demo (B) stays possible later if a visitor ever needs to do something a static site can't. It would reuse the same seed.

## Consequences

- **Better:** about $0 and nothing to operate. The demo can ship before any cloud hosting is decided. The masking views, export role, `kintsugi_demo` database, `demo-refresh` job and demo Cloud Run service are no longer needed.
- **Worse:** anything computed on the server for the visitor's own input (template preview, block render, policy dry-run) works only for the inputs recorded at build time until that code also runs in the browser. The recorded responses must be rebuilt when the API changes; CI checks that every API route has one.
- **Next:** the design is in [`docs/design/delivery-data-and-public-demo.md`](../design/delivery-data-and-public-demo.md). Decision 001 is now only about hosting the real portal, and is still a Draft.
- **Undo:** the seed and the recording step serve a live demo (B) as well, so moving to it later only adds the server side.

## Input

On 2026-12-10 the owner chose a static demo over a live one, and synthetic data over a masked copy: "Static demo, synthetic replaces masked (we can use the public data from infra-nexus scans as mentioned)".
