<p align="left">
  <img src="./kintsugi192.png" width="96" alt="Kintsugi emblem">
</p>

# Kintsugi — Multi-Environment Cloud & Kubernetes Platform

> **Intentional, resilient cloud infrastructure.** Kintsugi provides a modular, GitOps-driven platform that balances rapid self-service in `Development` with strict isolation, observability, and FinOps cost controls in `Staging` and `Production`.

[![Terraform](https://img.shields.io/badge/IaC-Terraform-7B42BC?logo=terraform)](./terraform)
[![Kubernetes](https://img.shields.io/badge/Orchestration-Kubernetes-326CE5?logo=kubernetes)](./gitops)
[![GitOps](https://img.shields.io/badge/Delivery-GitOps-F05032?logo=git)](./gitops)
[![FinOps](https://img.shields.io/badge/FinOps-Enabled-2EA44F)](./docs/finops-and-sizing.md)

🎥 **[Watch the 2-Minute Platform Walkthrough (Loom / Asciinema)](#)** — *End-to-end demo: provisioning a new service, automated GitOps reconciliation, and live telemetry.*

---

# What is Kintsugi?

Kintsugi is the collection of effort I have made over the years to get a general platform going. It is not a "one-size-fits-all" solution. Instead, Kintsugi allows for flexibility and adaptibility.

For some of the high-level inspiration for this project, I will refer you to read this article on DORA about flexible infrastructure.
https://dora.dev/capabilities/flexible-infrastructure/

The name comes from the Japanese practice of taking broken pottery and repairing it using gold powder and urushi lacquer. The final product is as resilient as the original work of art, if not a little more. The resulting product is not only usable, but it is also a work of art.

The motto for this project is, "We learn from our former failures. Through perseverance, we rebuild boldly, beautifully and with firmness."

---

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

## Directory tree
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