# Kintsugi — notes for agents

An operator portal for mixed infrastructure: the portal itself
(Go API + Astro UI in `portal/`), the `kintsugi-audit` policy CLI and the VSCode bridge. It
reads the secret store and monitoring you already run
([docs/platform-requirements.md](docs/platform-requirements.md)); `examples/platform-services`
is a starter Compose stack that meets those requirements, checked in CI against them. Reference
infrastructure (Terraform, GitOps) belongs in `ccn8-caleb/infra-nexus`, not here. What works and what's sample data: [README.md, "At a glance"](README.md#at-a-glance).

Follow the AI build rules in the private repository `ccn8-caleb/org-philosophy`
(`ai-build-rules.md`); its `docs/project-conventions.md` holds the branch and CI
conventions this repository shares with the other concatn8 projects. If this session
can't read that repository, say so before starting.

- Running, configuring and testing the portal: [portal/README.md](portal/README.md).
  Sign-in and SSO: [docs/authentication.md](docs/authentication.md). Where a setting
  belongs (code, config, secret store): [docs/config-placement.md](docs/config-placement.md).
- Before calling a change done, run what CI (`.github/workflows/ci.yml`) runs for the
  parts you touched: in `portal/`, `gofmt -l .`, `go vet ./...`, `go test -race ./...`;
  in `portal/ui/`, `npm test` and `npm run build`.
- Security first: this is an operator console. Every new endpoint checks the caller's
  role, every change an operator makes is written to the audit log, and secrets never
  reach the UI, logs or the repository (the portal reads metadata only).
- Settings come from the environment and are all documented in `portal/.env.example`.
  A new setting is added there in the same change.
- Panels backed by sample data carry a *Sample data* badge. Keep it until the real
  integration exists, and update the README's status table when one lands.
- Branches: feature → `development` (checks only) → `master`. Only the owner merges to
  `master`.
- Versions and changelog (decision 003): every pull request into `development` adds a
  change file to `changes/` (`changes/README.md`), or carries the `no changelog` label.
  Never edit `VERSION` or `CHANGELOG.md` by hand: the Prepare release workflow writes
  them on the release pull request, and CI tags every push to `master` `v<version>`.
