<p align="left">
  <img src="./kintsugi192.png" width="96" alt="Kintsugi emblem">
</p>

# Kintsugi — Multi-Environment Cloud & Kubernetes Platform

> **Intentional, resilient cloud infrastructure.** Kintsugi provides a modular, GitOps-driven platform that balances rapid self-service in `Development` with strict isolation, observability, and FinOps cost controls in `Staging` and `Production`.

**Status:** early development. The operator portal works today; the Terraform and GitOps layers are planned. See [Project status](#project-status).

**Version:** see [`VERSION`](./VERSION); what each release changed is in [`CHANGELOG.md`](./CHANGELOG.md).

---

# What is Kintsugi?

Kintsugi is the collection of effort I have made over the years to get a general platform going. It is not a "one-size-fits-all" solution. Instead, Kintsugi allows for flexibility and adaptability.

For some of the high-level inspiration for this project, I will refer you to read this article on DORA about flexible infrastructure.
https://dora.dev/capabilities/flexible-infrastructure/

The name comes from the Japanese practice of taking broken pottery and repairing it using gold powder and urushi lacquer. The final product is as resilient as the original work of art, if not a little more. The resulting product is not only usable, but it is also a work of art.

The motto for this project is, "We learn from our former failures. Through perseverance, we rebuild boldly, beautifully and with firmness."

---

## Project status

| Component | Status | What it does today |
|---|---|---|
| **Portal** ([`portal/`](./portal)) | ✅ Working | Operator dashboard (Go API + Astro UI). Sign-in with password + authenticator or SSO (Authentik, Microsoft 365; Microsoft 365 verified against a real tenant, Authentik only against a fake provider so far, see [`docs/sso-verification.md`](./docs/sso-verification.md)); invitation-only accounts with viewer / operator / admin roles; audit log; policy scan of repo manifests and Docker labels; live view of local Docker containers; customizable summary cards with real metrics (containers, host capacity and disk, policy, scans, users, templates, estimated hosting cost); template builder. |
| **`kintsugi-audit` CLI** ([`portal/cmd/kintsugi-audit`](./portal/cmd/kintsugi-audit)) | ✅ Working | Checks Kubernetes labels, Terraform tags and Docker labels against the repository's policy rules (`.kintsugi/policies/`), locally or in CI, and uploads the results. Exits non-zero on violations. |
| **Pipelines** | ✅ Working | Takes the JSON reports of [build-helpers](https://github.com/ccn8-caleb/build-helpers)' `bh run` from CI or local runs (`kintsugi-audit upload-bh-report`) and shows each run's steps, outcomes and tool summaries, plus which steps are slowest and fail most over the last 30 runs. Importing reports from GitHub Actions artifacts, with a *Repositories* page of pull requests, branches and CI across repositories, is proposed ([decision 006](./docs/decisions/006-kintsugi-reads-repositories-pull-requests-and-ci-runs-from-github.md), draft). |
| **Public demo** ([`portal/cmd/kintsugi-demo`](./portal/cmd/kintsugi-demo), [design](./docs/design/delivery-data-and-public-demo.md)) | 🟡 Built, not live yet | The portal as a static site on GitHub Pages (`kintsugi-demo.concatn8.com`): synthetic data and public scans of infra-nexus, answered in the browser from recorded API responses, with a role switcher. Goes live with release 0.7.0. |
| **VSCode bridge** ([`tools/vscode-bridge/`](./tools/vscode-bridge)) | ✅ Working | Lets the portal open repo files and run CLI commands in VSCode (each command asks for confirmation). |
| **Configs & Secrets** ([design](./docs/design/secrets-inventory.md)) | ✅ Working | Compares what the repository declares, what running containers use and what one secret store holds (OpenBao or Vault KV v2, or AWS SSM; [what it needs](./docs/platform-requirements.md#secret-store)), reading metadata only. *Rotate* shows the store's CLI command; the value is typed in your terminal, never in the portal. Several stores at once (AWS Secrets Manager, Azure Key Vault…), with rotation through the store and a second approver, is decided but not built ([decision 004](./docs/decisions/004-kintsugi-reads-several-secret-stores-and-rotates-only-through-the-store.md)). |
| **Cluster panels** | 🟡 Sample data | The Clusters page and the Overview's infrastructure panel show sample data, with a *Sample data* badge, until the cluster integration exists. |
| **Template builder** | 🟡 Partly working | In-app editor with drag-and-drop building blocks for Terraform, Kubernetes, GitHub Actions and configuration files; operators draft, admins publish; parameter forms with live preview and policy check. Writing generated files into your repo (via the VSCode bridge) is not built yet. |
| **Grafana links** | ✅ Working | Each container on *Platform Containers* and the *Overview* links to its Grafana dashboard, and *Settings → Integrations* checks that Grafana answers. It needs Grafana, with Prometheus collecting container metrics from cAdvisor ([what it needs](./docs/platform-requirements.md#monitoring); [example stack](./examples/platform-services/README.md)). |
| **Cloud foundation** (`infra/`, Terraform) | ⏳ Planned | — |
| **Cluster state** (`gitops/`, Flux) | ⏳ Planned | — |
| **FinOps** (cost estimation, off-hours scaling) | ⏳ Planned | — |

## Quick start

Run the portal locally (needs Docker, Go and Node):

```sh
cd portal
npm run dev           # starts Postgres, builds the UI, runs the server in dev mode (localhost only)
```

Open <http://localhost:9500> and sign in as `admin@kintsugi.local` / `kintsugi-dev` with code `000000`. Details, configuration and tests: [`portal/README.md`](./portal/README.md). Sign-in and SSO setup: [`docs/authentication.md`](./docs/authentication.md).

For *Configs & Secrets* and the Grafana links, the portal reads a secret store and Grafana ([what it needs](./docs/platform-requirements.md)). If you don't run them, [`examples/platform-services`](./examples/platform-services/README.md) starts OpenBao, Grafana, Prometheus and cAdvisor with one `docker compose up`.

## Repository layout

```
kintsugi/
├── docs/
│   └── authentication.md       # Sign-in, roles, Authentik / Microsoft 365 SSO setup
├── portal/                     # Operator portal
│   ├── cmd/server/             # HTTP server (API + embedded UI)
│   ├── cmd/kintsugi-audit/     # Policy-scan CLI
│   ├── internal/               # auth, config, db (+ SQL migrations), server, audit, docker
│   ├── ui/                     # Astro front end (built into the server binary)
│   ├── Dockerfile              # Distroless production image
│   ├── docker-compose.yml      # Local Postgres (+ optional portal container)
│   └── .env.example            # Every setting, documented
└── tools/
    └── vscode-bridge/          # VSCode extension for "open in VSCode" / "run in terminal"
```

---

# Roadmap: target platform

This is where Kintsugi is headed. Most of it is **not built yet**; see [Project status](#project-status).

## 1. Platform Overview & Business Alignment

Modern engineering teams face a tension between developer speed and cloud spend. Kintsugi solves this by separating foundational cloud provisioning from declarative application delivery, tailored to distinct business requirements across environments:

* **Addressing Distinct Use Cases:** `Development` prioritizes fast iteration and low-cost shared resources, while `Staging` and `Production` enforce strict network segmentation, dedicated data tiers, and automated rollback guardrails.
* **Cost Reduction & FinOps Integration:** Right-sized node pools, off-hours compute scaling in non-production environments, and automated PR cost estimation (`Infracost`) keep infrastructure spend predictable and attributable by team/service.
* **Zero-Touch Release Management:** Declarative GitOps workflows eliminate manual cluster access and configuration drift across all environments.

---

## 2. System Architecture

Kintsugi is organized into four distinct operational layers separating static cloud infrastructure from dynamic Kubernetes workloads:

```mermaid
flowchart TB
    subgraph L1["1. Cloud Foundation (Terraform)"]
        ACC["Account & IAM Segmentation"]
        NET["Base Cloud Networking (VPC / Subnets)"]
        K8S["Managed Kubernetes Service"]
        DB["Managed Database Tier"]
        ACC --> NET --> K8S
        NET --> DB
    end

    subgraph L2["2. Stack-Wide Config & Secrets"]
        CFG["Configuration Storage (SSM / ConfigMaps)"]
        SEC["Secrets Storage (Cloud Secret Manager + KMS)"]
    end

    subgraph L3["3. Kubernetes & Release Management (GitOps)"]
        GIT["GitOps Controller (Pull-Based Reconciliation)"]
        GW["Kubernetes Networking (Gateway & Services)"]
        ENV_DEV["Development Environment"]
        ENV_PROD["Staging & Production Environments"]
        GIT --> GW
        GIT --> ENV_DEV
        GIT --> ENV_PROD
    end

    subgraph L4["4. Observability & FinOps"]
        OBS["Stack-Wide Logging + Monitoring"]
        FIN["FinOps Cost Allocation & Scaling Policies"]
    end

    L1 --> L2
    L2 --> L3
    L3 --> L4
    L1 -.-> L4

```

## 3. Planned repository layout

<details>
<summary>Full target layout (most directories don't exist yet)</summary>

```
kintsugi/
├── .github/
│   ├── CODEOWNERS                      # Maps directories to Platform vs. App team ownership
│   └── workflows/
│       ├── ci-terraform.yml            # terraform fmt, validate, plan + Infracost PR comments
│       ├── ci-gitops.yml               # kubeconform + flux diff manifest validation on PRs
│       └── ci-portal.yml               # Astro typecheck, build, and preview deployment
│
├── docs/                               # Single source of truth for Markdown docs (GitHub + Astro)
│   ├── adr/                            # Architecture Decision Records (001–004)
│   ├── runbooks/                       # Day-2 incident response & rollback procedures
│   ├── finops-and-sizing.md            # Cost models, off-hours schedules, and scaling tiers
│   └── onboarding-an-app.md            # Developer "Golden Path" guide
│
├── infra/                              # Layer 1: Cloud Foundation (Terraform / OpenTofu)
│   ├── README.md                       # Explains state management, module inputs, and outputs
│   ├── modules/                        # Reusable platform building blocks
│   │   ├── account-iam/                # Cloud account baselines, OIDC roles, least-privilege IAM
│   │   ├── networking/                 # VPC, public/private subnets, NAT, routing
│   │   ├── kubernetes/                 # Managed K8s control plane + node pools (Spot/On-Demand)
│   │   ├── database/                   # Managed DB instances + automated backup policies
│   │   ├── secrets-bridge/             # Cloud Secret Manager / SSM parameters + KMS keys
│   │   └── flux-bootstrap/             # Bootstraps Flux controllers via the Flux Terraform Provider
│   └── environments/                   # Isolated state roots per environment
│       ├── dev/
│       ├── staging/
│       └── prod/
│
├── gitops/                             # Layer 2: Declarative Cluster State (Flux CD)
│   ├── README.md                       # Explains Kustomize base/overlay structure & sync order
│   ├── clusters/                       # Entrypoints per cluster (GitRepository & Kustomization CRDs)
│   │   ├── dev/
│   │   ├── staging/
│   │   └── prod/
│   ├── infrastructure/                 # Platform controllers & cluster-wide add-ons
│   │   ├── bases/                      # Gateway API, External Secrets Operator, Prometheus/Grafana
│   │   └── overlays/                   # Environment-specific sizing, ingress, and alert routing
│   │       ├── dev/
│   │       ├── staging/
│   │       └── prod/
│   └── apps/                           # Application runtimes
│       ├── bases/                      # Base Deployments, Services, HTTPRoutes, ExternalSecrets
│       └── overlays/                   # Environment image tags, replica counts, and FinOps schedules
│           ├── dev/
│           ├── staging/
│           └── prod/
│
├── portal/                             # Layer 3: Astro Starlight IDP (Docs + Dashboards + PR Controls)
│   ├── README.md                       # Local dev setup & PUBLIC_DEMO_MODE instructions
│   ├── astro.config.mjs                # Starlight + SSR adapter configuration
│   └── src/
│       ├── content/docs/               # Symlinked or synced directly from root /docs
│       ├── components/                 # Interactive islands (ClusterHealth, FinOpsCard, EnvControls)
│       └── pages/api/                  # SSR endpoints (Prometheus proxy, GitHub PR triggers)
│
├── .pre-commit-config.yaml             # Local hooks: tflint, kubeconform, SOPS encryption check
├── Taskfile.yml                        # Single command entrypoint (`task --list`) for the whole repo
└── README.md                           # 60-second executive overview, Mermaid diagram, and quickstart
```

</details>
