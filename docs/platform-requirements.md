# What Kintsugi needs from your platform

Kintsugi doesn't run a secret store or a monitoring stack of its own: it reads the ones you
already have. Each is optional. Without one, the page or links that use it explain what's
missing, and the rest of the portal works.

*Settings → Integrations* shows each one's state: whether it's set, whether the portal reaches
it, and what it found.

**Don't run them yet?** [`examples/platform-services`](../examples/platform-services/README.md)
starts OpenBao, Grafana, Prometheus and cAdvisor with Docker Compose, set up for the portal.

| Kintsugi feature | Needs | Settings |
|---|---|---|
| *Configs & Secrets*: the store layer | A secret store: OpenBao or HashiCorp Vault (KV v2), or AWS Systems Manager Parameter Store | `SECRETS_BACKEND` and the store's settings ([below](#secret-store)) |
| *Platform Containers*, *Overview*, *Clusters*: Grafana links | Grafana, with Prometheus collecting container metrics from cAdvisor | `GRAFANA_ROOT_URL` ([below](#monitoring)) |
| *Platform Containers*: the containers themselves | The Docker Engine API, and labels on the containers to watch | `DOCKER_HOST` ([below](#containers)) |

## Secret store

The *Configs & Secrets* page compares what the repository declares and what running containers
use with what the store holds. It reads **metadata only**: names, versions and dates, never a
value. How the page works: [`design/secrets-inventory.md`](./design/secrets-inventory.md).

| `SECRETS_BACKEND` | What it needs | Settings |
|---|---|---|
| `openbao` | OpenBao or HashiCorp Vault with a KV version 2 engine. A token whose policy allows only `list` and `read` on the engine's metadata | `OPENBAO_ADDR`; `OPENBAO_TOKEN`, or `OPENBAO_TOKEN_FILE` for a mounted token; `OPENBAO_MOUNT` (default `secret`); `OPENBAO_NAMESPACE` (Vault Enterprise, OpenBao namespaces) |
| `aws-ssm` | AWS Systems Manager Parameter Store, and credentials allowed `ssm:DescribeParameters` only | `AWS_REGION` and the standard AWS credential chain (profile, instance or task role, environment); `SSM_ENDPOINT` for a stand-in such as LocalStack |
| empty | Nothing: the page shows the repository and runtime layers only | |

`SECRETS_PREFIX` limits the entries read: an SSM path (`/kintsugi/`) or a path under the KV
mount (`apps/`). `SECRETS_MAX_AGE_DAYS` (default 90) is when an entry counts as due for
rotation.

The OpenBao or Vault policy, with the mount and prefix filled in:

```hcl
path "secret/metadata/apps/*" {
  capabilities = ["list", "read"]
}
```

Nothing more is needed: Kintsugi never reads `secret/data/...`. Rotation is done with the
store's own CLI, which *Rotate* shows; the value is typed in your terminal, never in the portal.

**For local development,** any OpenBao or Vault server works: the
[example stack](../examples/platform-services/README.md), or a dev server (`bao server -dev`, or
`vault server -dev`), which starts unsealed in memory with KV version 2 at `secret/`. Put a
few entries under the prefix and give the portal a token with the policy above.

## Monitoring

The portal doesn't read metrics from Prometheus: it links to Grafana dashboards, and checks that
Grafana answers.

- **Grafana** at `GRAFANA_ROOT_URL`: the address browsers use, the same value as Grafana's own
  `root_url`. The portal checks `GET /api/health` for *Settings → Integrations*.
- **A per-container dashboard with uid `kintsugi-containers`.** Each container on *Platform
  Containers* and the *Overview* links to
  `/d/kintsugi-containers?var-container=<container name>`, so the dashboard needs a variable
  named `container` whose values are Docker container names.
- **Prometheus scraping cAdvisor** feeds that dashboard: cAdvisor's `name` label is the
  container name. For example, a variable from
  `label_values(container_last_seen, name)` and panels from
  `sum by (name) (rate(container_cpu_usage_seconds_total{name=~"$container"}[$__rate_interval]))`
  and `container_memory_working_set_bytes{name=~"$container"}`.
- **A per-cluster dashboard with uid `k8s-cluster`**, when you use the *Clusters* page: it links to
  `/d/k8s-cluster?var-cluster=<cluster name>`.

Anything else (node-exporter for the host, alerting, logs, sign-in to Grafana) is up to your
stack. The portal's own host cards (CPU, memory, disk) read the host directly
(`METRICS_DISK_PATHS`) and don't need Prometheus.

## Containers

*Platform Containers* reads the Docker Engine API at `DOCKER_HOST` (a unix socket or plain
`tcp://`). It shows containers labelled `kintsugi.watch=true`. The default policy rule
`docker-watch-labels` also expects a `kintsugi.tier` on each. Label the containers you want to
watch, in Compose:

```yaml
services:
  grafana:
    labels:
      kintsugi.watch: "true"
      kintsugi.tier: platform
```
