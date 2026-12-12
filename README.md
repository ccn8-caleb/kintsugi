<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/readme/lockup-dark.svg">
    <img src="docs/readme/lockup-light.svg" alt="Kintsugi 金継ぎ" width="440">
  </picture>
</p>

<p align="center">
  An operator portal that brings mixed infrastructure into one control tower: containers, policy scans,<br>
  pipelines, repositories, configs and secrets, and templates in one place, with roles and an audit log.
</p>

<p align="center">
  <a href="CHANGELOG.md"><img alt="Latest release" src="https://img.shields.io/github/v/tag/ccn8-caleb/kintsugi?sort=semver&label=version&color=d8a85a"></a>
  <a href="https://github.com/ccn8-caleb/kintsugi/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/ccn8-caleb/kintsugi/actions/workflows/ci.yml/badge.svg?branch=master"></a>
  <a href="#tests-and-coverage"><img alt="Coverage 75%" src="https://img.shields.io/badge/coverage-75%25-f59e0b"></a>
  <a href="LICENSE.md"><img alt="MIT licence" src="https://img.shields.io/badge/licence-MIT-64748b"></a>
</p>

<p align="center">
  <b><a href="https://kintsugi-demo.concatn8.com">Open the demo</a></b> ·
  <a href="CHANGELOG.md">Changelog</a> ·
  <a href="https://github.com/ccn8-caleb/kintsugi/issues">Report a problem</a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/readme/overview-dark.webp">
    <img src="docs/readme/overview-light.webp" alt="The portal's Overview: summary cards for containers, CPU and memory, host storage, policy violations and compliance, the last audit scan, pipeline runs, audit events, estimated monthly cost and templates, then the clusters and platform containers" width="860">
  </picture>
</p>

## At a glance

| | |
| --- | --- |
| **Version** | Alpha: early development. The badge above shows the latest release, and the [changelog](CHANGELOG.md) what each one changed. A [public demo](https://kintsugi-demo.concatn8.com) runs in the browser on synthetic data |
| **Tests** | 216 Go tests (309 with subtests) in 18 packages: **75% of statements** and 90% of functions across the portal and CLI, against a real PostgreSQL. Go measures statements, not lines or branches. Plus 114 UI unit tests, 52 browser tests against the running portal and 37 against the demo; the UI's own coverage isn't measured yet. [Details](#tests-and-coverage) |
| **Requires** | Docker, Go and Node to run it locally (PostgreSQL comes up in Docker). A secret store and Grafana are optional ([what it needs](docs/platform-requirements.md)) |
| **Your data** | In the portal's PostgreSQL. It reads metadata only: secret values are never read from the store, and nothing is written to GitHub or the clusters |

What works today, and what's sample data or still planned:

| Part | Status | What it does today |
|---|---|---|
| **Portal** ([`portal/`](portal)) | ✅ Working | Operator dashboard (Go API + Astro UI). Sign-in with a password and authenticator, or SSO (Microsoft 365, verified against a real tenant; Authentik, so far only against a fake provider: [verification](docs/sso-verification.md)). Invitation-only accounts with viewer, operator and admin roles, an audit log, and summary cards with real metrics |
| **Audits & policy** ([`kintsugi-audit`](portal/cmd/kintsugi-audit)) | ✅ Working | Checks Kubernetes labels, Terraform tags and Docker labels against the repository's policy rules (`.kintsugi/policies/`), locally or in CI, and uploads the results. Exits non-zero on violations |
| **Platform containers** | ✅ Working | Live view of the Docker host's watched containers, with resources, networks and the `docker` commands to look closer, and a link to each one's Grafana dashboard |
| **Pipelines** | ✅ Working | The JSON reports of [build-helpers](https://github.com/ccn8-caleb/build-helpers)' `bh run`, from CI or local runs (`kintsugi-audit upload-bh-report`): each run's steps, outcomes and tool summaries, and which steps are slowest and fail most. Reports saved as artifacts by a synced repository's GitHub Actions runs are imported automatically |
| **Repositories** ([decision 006](docs/decisions/006-kintsugi-reads-repositories-pull-requests-and-ci-runs-from-github.md)) | ✅ Working | Branches, pull requests with review and CI state, Actions runs and commits waiting for a release, synced read-only from GitHub on a schedule you set. Off until you [add a source and a token](portal/README.md#github-repositories) |
| **Configs & secrets** ([design](docs/design/secrets-inventory.md)) | ✅ Working | Compares what the repository declares, what running containers use and what one secret store holds (OpenBao or Vault KV v2, or AWS SSM), reading metadata only. *Rotate* shows the store's CLI command; the value is typed in your terminal, never in the portal. Several stores, with rotation through the store and a second approver, is decided but not built ([decision 004](docs/decisions/004-kintsugi-reads-several-secret-stores-and-rotates-only-through-the-store.md)) |
| **Templates** | 🟡 Partly working | A builder with building blocks for Terraform, Kubernetes, GitHub Actions and configuration files; operators draft, admins publish; parameter forms with a live preview and policy check. Writing the generated files into your repository (through the VSCode bridge) isn't built yet |
| **VSCode bridge** ([`tools/vscode-bridge/`](tools/vscode-bridge)) | ✅ Working | Lets the portal open repository files and run CLI commands in VSCode, each command after you confirm it |
| **Public demo** ([`kintsugi-demo`](portal/cmd/kintsugi-demo), [design](docs/design/delivery-data-and-public-demo.md)) | ✅ Live | The portal as a static site at [kintsugi-demo.concatn8.com](https://kintsugi-demo.concatn8.com): synthetic data and public scans of infra-nexus, answered in the browser from recorded API responses, with a role switcher |
| **Clusters** | 🟡 Sample data | The Clusters page and the Overview's infrastructure panel show sample data, with a *Sample data* badge, until the cluster integration exists |

## Contents

- [Using Kintsugi](#using-kintsugi): [What it's for](#what-its-for) · [Screenshots](#screenshots) · [Getting started](#getting-started) · [Features](#features)
- [Developing](#developing): [Built with](#built-with) · [Running it locally](#running-it-locally) · [Tests and coverage](#tests-and-coverage) · [Repository layout](#repository-layout) · [Documentation](#documentation) · [Versions and releases](#versions-and-releases)
- [Credits and licence](#credits-and-licence)

---

## Using Kintsugi

### What it's for

Kintsugi is a control tower for mixed infrastructure: it brings separate stacks together, gets meaningful data out of them, and takes you straight to the in-depth tooling when something needs doing. It isn't one-size-fits-all; it's meant to adapt. Some of the inspiration is DORA's [flexible infrastructure](https://dora.dev/capabilities/flexible-infrastructure/) capability.

It's the place an operator checks what's running, whether it follows the policy rules, how the pipelines are doing and where configuration and secrets come from, without handing anyone the keys. It doesn't provision infrastructure itself: for reference Terraform modules, cloud environments and GitOps clusters, see [infra-nexus](https://github.com/ccn8-caleb/infra-nexus). What's next is on the [roadmap](docs/roadmap.md).

The name comes from the Japanese art of repairing broken pottery with lacquer and gold: the mended piece is as strong as the original, and more beautiful for its history. The project's motto: *"We learn from our former failures. Through perseverance, we rebuild boldly, beautifully and with firmness."*

### Screenshots

All from the [demo](https://kintsugi-demo.concatn8.com), on synthetic data.

| | |
| --- | --- |
| <img src="docs/readme/audits.webp" alt="Audits & Policy: the latest scans from the portal, the CLI and infra-nexus, and the tagging and label policy results with violations and drift" width="420"> | <img src="docs/readme/pipelines-dark.webp" alt="Pipelines in the dark theme: bh run reports from CI, each with its repository, ref, result, steps, time and slowest step" width="420"> |
| <img src="docs/readme/secrets.webp" alt="Configs & Secrets: the secrets the repository declares, the store holds and containers use, with findings such as rotation due or not declared" width="420"> | <img src="docs/readme/templates.webp" alt="Templates: the template library with versions and review status, and the building blocks templates are made from" width="420"> |
| <img src="docs/readme/template-builder.webp" alt="The template builder: a Deployment's text in an editor, framed with the block it came from, and a health probes block framed inside it" width="420"> | <img src="docs/readme/hud-dark.webp" alt="HUD mode in the dark theme: the summary cards fill the screen under a bar that lists changes" width="420"> |
| <img src="docs/readme/containers.webp" alt="Platform Containers: the watched containers with their image, state, CPU and memory, and links to details and Grafana" width="420"> | <img src="docs/readme/card-details.webp" alt="The Container CPU card's pop-up over the Overview: the busiest container's resources, image, networks and labels" width="420"> |
| <img src="docs/readme/phone-overview.webp" alt="The Overview on a phone in the dark theme, its summary cards two to a row" width="200"> | |

### Getting started

1. Try it without installing anything: [open the demo](https://kintsugi-demo.concatn8.com) and switch roles in its banner.
2. To run it, clone the repository and start the portal: `cd portal && npm run dev` (needs Docker, Go and Node).
3. Open <http://localhost:9500> and sign in as `admin@kintsugi.local` / `kintsugi-dev` with code `000000` (dev mode only).
4. Invite your team under **Settings → Users & Access**, and set up SSO with [the authentication guide](docs/authentication.md).
5. Point it at your platform: a secret store and Grafana ([what it needs](docs/platform-requirements.md); [`examples/platform-services`](examples/platform-services/README.md) starts OpenBao, Grafana, Prometheus and cAdvisor with one `docker compose up`).

### Features

- **Overview:** summary cards you choose (containers, host capacity and disk, policy, scans, pipelines, pull requests, users, templates, estimated hosting cost), drawn in one of three styles, then the clusters and the platform containers. Clicking a card opens what's behind its number without leaving the page. **HUD mode** shows the cards full screen with a bar of what's changed, for a wall display.
- **Platform containers:** each watched container's state, health, resources and networks, as a list, tiles or a network map, with its `docker logs`/`stats`/`inspect` commands and a Grafana link.
- **Audits & policy:** scans from the portal and from CI, every resource against the tagging and label rules, and a dry run of a rule as you edit it.
- **Pipelines:** runs reported by `bh run`, each run's steps, and each step's median and 90th-percentile time and failure rate over the last 30 runs.
- **Repositories:** each GitHub repository's open pull requests, branches without one, CI runs and unreleased commits, the ones needing attention first.
- **Configs & secrets:** what's declared, used and stored, cross-referenced, with what needs attention first.
- **Templates:** a library of templates built from reviewed blocks, with a form and live preview to generate files. The builder is a text editor where each block's text keeps a labelled frame however much it's edited, with inputs, output and version history in tabs of one page, undo and redo, and a diff between any two versions. It works on a tablet or phone.
- **Settings:** users and roles, environments, policies, costs, GitHub sync interval, branding (name and sign-in message), access tokens for tools, and integrations.
- **Security:** two-factor sign-in or SSO, every endpoint checked against the caller's role, every operator change in the audit log, and secrets never shown in the UI or logs.

---

## Developing

### Built with

A Go server (`net/http`, PostgreSQL through pgx, OIDC for SSO) that serves a JSON API and embeds the Astro front end, built as one binary and a distroless image. The UI is TypeScript with no framework, rendered through an escaping `html` template tag. The `kintsugi-audit` CLI shares the server's policy engine. The VSCode bridge is a small TypeScript extension.

### Running it locally

```sh
cd portal
npm run dev    # starts Postgres, builds the UI, runs the server in dev mode (localhost only)
```

Configuration, every setting (`portal/.env.example`), the Docker image and the API are in [`portal/README.md`](portal/README.md).

### Tests and coverage

| Suite | What it covers | Run it |
| --- | --- | --- |
| **Go** (216 tests, 309 with subtests) | The API with every role, sign-in and SSO against a fake provider, the policy engine, the scanners, the secret stores against fakes, pipeline reports, the GitHub sync against a fake GitHub, the demo recorder. Integration tests use a real PostgreSQL | In `portal/`: `go test -race ./...` with `KINTSUGI_TEST_DATABASE_URL` set |
| **UI unit** (114) | Rendering helpers, the demo's in-browser API, formatting | In `portal/ui/`: `npm test` |
| **Browser** (52) | Every page against the running portal in Chromium, phones included | In `portal/ui/`: `npm run test:e2e` |
| **Demo** (37) | Every page of the static demo in each role, with no request it can't answer | In `portal/ui/`: `npm run test:e2e-demo` after building the demo |

Go coverage is **75% of statements** and 90% of functions, measured across all the Go packages (`go test -coverpkg=./... ./...`) on 2026-12-12. Go doesn't measure lines or branches. The UI's coverage isn't measured yet. CI runs every suite on each pull request ([`ci.yml`](.github/workflows/ci.yml)), and `gofmt`, `go vet` and `astro check` too.

### Repository layout

```
kintsugi/
├── portal/                  # The operator portal
│   ├── cmd/server/          # HTTP server: API + embedded UI
│   ├── cmd/kintsugi-audit/  # Policy-scan and upload CLI
│   ├── cmd/kintsugi-demo/   # Builds the public demo's recordings
│   ├── internal/            # auth, config, db (+ SQL migrations), server, audit, pipeline, github, secrets, ...
│   ├── ui/                  # Astro front end, unit, browser and demo tests
│   └── .env.example         # Every setting, documented
├── tools/vscode-bridge/     # VSCode extension: open in VSCode, run in the terminal
├── examples/                # A starter platform-services stack (OpenBao, Grafana, Prometheus)
├── docs/                    # Guides, decisions, designs and the roadmap
└── changes/                 # One change file per pull request, for the next release's changelog
```

### Documentation

- [Authentication](docs/authentication.md): sign-in, roles, Authentik and Microsoft 365 SSO.
- [Platform requirements](docs/platform-requirements.md): what the portal needs from a secret store and monitoring.
- [Where a setting belongs](docs/config-placement.md): code, configuration or the secret store.
- [Decisions](docs/decisions/) and [designs](docs/design/): why it works the way it does.
- [Roadmap](docs/roadmap.md): what's being built, what's next, and what isn't in scope.

### Versions and releases

Pull requests go from a feature branch into `development` (checks only), then to `master`, where each push is a release tagged `v<version>` and the demo is redeployed. Every pull request into `development` adds a change file to [`changes/`](changes/README.md); the release pull request turns them into the [changelog](CHANGELOG.md) entry and the new [`VERSION`](VERSION). Neither is edited by hand.

---

## Credits and licence

Kintsugi is released under the [MIT licence](LICENSE.md). It's part of the concatn8 family, with [build-helpers](https://github.com/ccn8-caleb/build-helpers) (whose `bh run` reports feed *Pipelines*) and [infra-nexus](https://github.com/ccn8-caleb/infra-nexus) (whose scans fill the demo).

Built on:

| Part | Licence |
| --- | --- |
| [pgx](https://github.com/jackc/pgx) (PostgreSQL driver) | MIT |
| [go-oidc](https://github.com/coreos/go-oidc) and [golang.org/x/oauth2](https://pkg.go.dev/golang.org/x/oauth2) (SSO) | Apache 2.0, BSD 3-Clause |
| [golang-jwt](https://github.com/golang-jwt/jwt) | MIT |
| [golang.org/x/crypto](https://pkg.go.dev/golang.org/x/crypto) (password hashing) | BSD 3-Clause |
| [AWS SDK for Go v2](https://github.com/aws/aws-sdk-go-v2) (SSM secret store) | Apache 2.0 |
| [HCL](https://github.com/hashicorp/hcl) and [go-cty](https://github.com/zclconf/go-cty) (reading Terraform) | MPL 2.0, MIT |
| [go-yaml](https://github.com/yaml/go-yaml) (reading YAML) | MIT and Apache 2.0 |
| [go-qrcode](https://github.com/skip2/go-qrcode) (authenticator setup) | MIT |
| [mockoidc](https://github.com/oauth2-proxy/mockoidc) (tests only) | MIT |
| [Astro](https://astro.build) | MIT |
| [Monaco Editor](https://github.com/microsoft/monaco-editor) (template editor) | MIT |
| [Plus Jakarta Sans](https://fonts.google.com/specimen/Plus+Jakarta+Sans) and [JetBrains Mono](https://www.jetbrains.com/lp/mono/), from Google Fonts | SIL Open Font License 1.1 |
| [Inter](https://rsms.me/inter/) and [Noto Sans JP](https://fonts.google.com/noto/specimen/Noto+Sans+JP), as outlines in the README's lockup | SIL Open Font License 1.1 |
