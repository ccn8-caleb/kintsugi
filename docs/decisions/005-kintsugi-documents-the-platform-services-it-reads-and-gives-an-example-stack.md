# 005 Kintsugi documents the platform services it reads, and gives an example stack

## Status

Decided (2026-12-11).

## Context

Kintsugi grew two Docker Compose stacks under `infra/`: `infra/monitoring` (Grafana, Prometheus, cAdvisor, node-exporter, and a Go generator for the dashboards) and `infra/openbao` (an OpenBao server and a Go tool that sets it up). They were built to give the portal something real to link to and read on the owner's machine.

They were the owner's setup, not Kintsugi's. The portal only links to a Grafana dashboard and checks `/api/health`, and only lists metadata in a secret store; it works with any Grafana that has the right dashboard and any OpenBao, Vault or AWS SSM. The stacks carried that machine's choices (its sign-in provider, its apps, cloud secrets engines), two Go modules and two CI jobs, and made the docs read as if Kintsugi needed this exact setup. The same services now exist as Kubernetes modules in infra-nexus (`openbao`, `monitoring`), and the owner's machine runs its own copies from a private repository, with the machine's secrets beside them.

Kintsugi is public, though, and someone trying it may run neither service. Telling them only what to provide leaves them to assemble a secret store and a monitoring stack before they see two of the portal's pages work.

## Criteria

- Kintsugi's docs say what it needs, not how one machine provides it, so anyone can point it at their own services.
- Someone without these services can start them in a few commands.
- What Kintsugi does provide is tested against what the portal needs, so the two can't drift apart.
- Nothing running on the owner's machine is lost in the move.

## Options

**A. Keep the stacks in Kintsugi.** Nothing moves, but the docs stay tied to one machine, and the stacks keep growing beside infra-nexus's modules.

**B. Requirements only.** `docs/platform-requirements.md` and nothing to run. The cleanest split, but a newcomer has to build both services before trying the pages that use them.

**C. Requirements, plus an example stack (chosen).** The requirements page is the contract. `examples/platform-services` is a small Compose stack that meets it, with only what the portal needs, and CI starts it and checks it against the contract on every pull request.

## Decision

Option C:

- **[`docs/platform-requirements.md`](../platform-requirements.md) is the contract:** the settings, the minimum permissions, the Grafana dashboard uids and variables the portal links to, and the Docker labels it reads. A change to any of these updates that page and the example, and says **Breaking:** in its change file when users must change their setup.
- **[`examples/platform-services`](../../examples/platform-services/README.md) is a starter, not a platform:**
  - OpenBao with a metadata-only portal token, and Grafana, Prometheus and cAdvisor with the `kintsugi-containers` dashboard.
  - Each is a Compose profile, so users start only what they lack.
  - It runs on one host, plain HTTP on loopback; its README says what production needs instead.
  - It holds no one's real settings and nothing beyond the contract.
- **CI's `platform-example` job** starts the stack and runs its `smoke-test.sh`. That proves the portal token can list metadata but can't read values, that the dashboard exists with its `container` variable, and that cAdvisor's metrics arrive.
- **`infra/` is for the cloud foundation** (Terraform), as planned.
- **The owner's stacks keep their Compose project names** (`kintsugi-monitoring`, `kintsugi-openbao`) where they run now, so their volumes carry over.

## Consequences

- **Better:** the docs describe a contract anyone can meet, a newcomer has both services in one command, and the contract is tested, not only written down.
- **Worse:** the containers dashboard now has two copies, the example's JSON and the owner's generated one. The example's is the one CI holds to the contract; the other can change freely.
- **Next:** when the Clusters page uses real data, add the `k8s-cluster` dashboard to the example and to infra-nexus's monitoring module.
- **Undo:** bring `infra/` back from git history (the commit before this decision) with its CI jobs.

## Input

On 2026-12-10 the owner asked whether Kubernetes versions of OpenBao and monitoring made the Compose copies unnecessary, then: "So lets move those Compose tools into their own dev-tools repo, we can keep that private", and for this change: "we should make Kintsugi's documentation as generic as possible in regards to what it needs. OpenBao or a Secrets platform, Grafana + Prometheus and CAdvisor for monitoring". On 2026-12-11: "Can we give outside users an easy compose file to spin up these services themselves if they do not already have them?"
