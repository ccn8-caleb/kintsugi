# 005 Kintsugi reads platform services and ships none

## Status

Decided (2026-12-10).

## Context

Kintsugi grew two Docker Compose stacks under `infra/`: `infra/monitoring` (Grafana, Prometheus, cAdvisor, node-exporter, and a Go generator for the dashboards) and `infra/openbao` (an OpenBao server and a Go tool that sets it up). They were built to give the portal something real to link to and read on the owner's machine.

They are not Kintsugi. The portal only links to a Grafana dashboard and checks `/api/health`, and only lists metadata in a secret store; it works with any Grafana that has the right dashboard and any OpenBao, Vault or AWS SSM. Keeping the stacks here meant two more CI jobs, two more Go modules to maintain, and docs that read as if Kintsugi needed this exact setup. The same services now exist as Kubernetes modules in infra-nexus (`openbao`, `monitoring`), the public reference infrastructure, and the owner's machine runs its own copies from a private repository, with the machine's secrets beside them.

## Criteria

- Kintsugi's docs say what it needs, not how one machine provides it, so anyone can point it at their own services.
- No platform service is maintained in two places.
- Nothing running on the owner's machine is lost in the move.

## Options

**A. Keep the stacks in Kintsugi.** Nothing moves, but the docs stay tied to one setup, and the stacks keep growing beside infra-nexus's modules.

**B. Move them into infra-nexus.** It is the reference infrastructure, but its Kubernetes modules already cover both, and a Docker host's own secrets and settings don't belong in a public repository.

**C. Kintsugi documents its requirements; the stacks live elsewhere (chosen).** `docs/platform-requirements.md` says what the portal needs from a secret store, from monitoring and from Docker. infra-nexus has a reference for Kubernetes, and the owner's machine runs the Compose stacks from a private repository.

## Decision

Option C:

- **Kintsugi ships no platform service.** `infra/` is for the cloud foundation (Terraform), as planned.
- **[`docs/platform-requirements.md`](../platform-requirements.md) is the contract:** the settings, the minimum permissions, the Grafana dashboard uids and variables the portal links to, and the Docker labels it reads. A change to any of these updates that page, and says **Breaking:** in its change file when users must change their setup.
- **The stacks keep their Compose project names** (`kintsugi-monitoring`, `kintsugi-openbao`) where they run now, so their volumes carry over.

## Consequences

- **Better:** the docs describe a contract anyone can meet; two CI jobs and two Go modules leave the repository.
- **Worse:** the `kintsugi-containers` dashboard the portal links to is no longer built here, so the uid and the `container` variable are a promise to keep across repositories; only the docs hold it.
- **Next:** when the Clusters page uses real data, add the `k8s-cluster` dashboard to infra-nexus's monitoring module, so the reference infrastructure meets the whole contract.
- **Undo:** bring the directories back from git history (the commit before this decision) with their CI jobs.

## Input

On 2026-12-10 the owner asked whether Kubernetes versions of OpenBao and monitoring made the Compose copies unnecessary, then: "So lets move those Compose tools into their own dev-tools repo, we can keep that private", and for this change: "we should make Kintsugi's documentation as generic as possible in regards to what it needs. OpenBao or a Secrets platform, Grafana + Prometheus and CAdvisor for monitoring".
