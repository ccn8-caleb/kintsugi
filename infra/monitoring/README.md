# Monitoring stack

Grafana dashboards for the Docker host and every container on it.

| Service | Role | Reachable at |
| --- | --- | --- |
| Grafana 13.2 | dashboards, sign-in | `http://localhost:3300` (`GRAFANA_PORT`) |
| Prometheus 3.15 | stores metrics (30 days / 10 GB) | `http://127.0.0.1:9090` (this machine only) |
| cAdvisor 0.60 | per-container CPU, memory, network, disk I/O, health, OOM kills | monitoring network only |
| node-exporter 1.12 | host CPU, memory, load, filesystems, disks, network | monitoring network only |

cAdvisor and node-exporter read the host's cgroups, `/proc` and `/sys` (read-only mounts), so they see every container without joining any app's network. All four containers carry `kintsugi.watch=true` and appear on Kintsugi's *Platform Containers* page.

## Start

```sh
cd infra/monitoring
cp .env.example .env        # set GRAFANA_ADMIN_PASSWORD (openssl rand -base64 24)
docker compose up -d
docker compose ps           # all four should become "healthy" within a minute
```

Sign in at `http://localhost:3300` as `admin`. The dashboards are in the **Kintsugi** folder:

- **Docker containers** (`/d/kintsugi-containers`): filter by Compose project and container. Tiles for running containers, CPU, memory, failing health checks and out-of-memory kills; graphs per container; a table of every container with health, memory limit and uptime. Link to one container with `?var-container=<name>`.
- **Docker host** (`/d/kintsugi-host`): CPU, memory, disks (every real filesystem, so `/home` shows up too), disk and network throughput, load against the number of CPUs.

Thresholds match Kintsugi's summary cards: storage 80/90%, memory 85/95%, load 1/2 per CPU.

Then point Kintsugi at it: `GRAFANA_ROOT_URL=http://localhost:3300` in the portal's environment (the default since this stack was added). The portal uses the same variable name as this stack, so one value can serve both.

## Change the dashboards

The dashboards are Go code, built with Grafana's [Foundation SDK](https://github.com/grafana/grafana-foundation-sdk) (`dashboards/`: one file per dashboard, shared panel styles and thresholds in `helpers.go`). The JSON in `grafana/dashboards/` is generated from it and committed, because that is what Grafana loads.

```sh
cd infra/monitoring
go run ./cmd/dashgen      # regenerate grafana/dashboards/*.json
go test ./...             # fails if the JSON is out of date, or panels overlap / lack queries
```

Grafana reloads the JSON within a minute. It refuses edits made in its UI, because they would be overwritten on the next load. To experiment, use **Save as** in Grafana to make a copy outside the Kintsugi folder, then port the change to Go. CI runs the same tests, plus `docker compose config` and `promtool check config`.

The files must stay readable by Grafana's user (UID 472; `dashgen` writes them as 0644). If Grafana restarts in a loop with `open /etc/grafana/dashboards: permission denied`, run `chmod 755 grafana/dashboards && chmod 644 grafana/dashboards/*.json`.

## Sign in with Authentik

1. In Authentik: **Applications → Create with provider**.
   - Name `Grafana`, slug `grafana`.
   - Provider: **OAuth2/OpenID**, client type **Confidential**.
   - Redirect URI (strict): `<GRAFANA_ROOT_URL>/login/generic_oauth`, e.g. `http://localhost:3300/login/generic_oauth`.
   - Scopes: keep `openid`, `email`, `profile` (Authentik's `profile` scope includes the user's groups).
2. Create the groups **Grafana Admins** and **Grafana Editors** and add people. Everyone else who can sign in gets **Viewer**. To limit who can sign in at all, bind a group or policy to the application.
3. In `.env`: set `GRAFANA_OAUTH_ENABLED=true`, the client ID and secret, `AUTHENTIK_URL`, and, if Authentik runs on this host and is reached via `localhost`, `AUTHENTIK_INTERNAL_URL=http://host.docker.internal:9990` (the Grafana container can't use `localhost` for that).
4. `docker compose up -d grafana`, then use **Sign in with Authentik** on the login page. Keep the local `admin` account as a break-glass login.

## App metrics (optional)

Some apps publish their own Prometheus metrics. For each one: turn metrics on in the app, connect Prometheus to that app's network, and uncomment its job in `prometheus/prometheus.yml`.

```yaml
# compose.yaml, prometheus service
    networks: [monitoring, authentik]
# and at the bottom
networks:
  authentik:
    name: authentik_default
    external: true
```

| App | Turn on | Target |
| --- | --- | --- |
| Authentik | on by default | `authentik-server-1:9300` |
| Gitea | `[metrics] ENABLED = true` in `app.ini` | `gitea:3000`, path `/metrics` |
| Navidrome | `ND_PROMETHEUS_ENABLED=true` | `navidrome-navidrome-1:4533`, path `/metrics` |
| Jellyfin | `<EnableMetrics>true</EnableMetrics>` in `config/system.xml`, then restart | `jellyfin:8096`, path `/metrics` |

Then `docker compose up -d prometheus` and check **Status → Targets** at `http://127.0.0.1:9090`. Dashboards for these apps are not included yet.

## Notes

- **Why `honor_timestamps: false` for cAdvisor:** cAdvisor stamps its own sample times, which stops Prometheus from noticing when a container goes away. Without it, a replaced container is counted twice for up to 5 minutes (for example, a stale "unhealthy" from its start-up).
- **cAdvisor permissions:** it runs unprivileged with `CAP_SYSLOG` and `/dev/kmsg`, which it needs to detect out-of-memory kills.
- **Netdata** (port 19999) is independent of this stack and can keep running.
- **Upgrades:** image versions are pinned in `compose.yaml`. Bump them deliberately and run `docker compose pull && docker compose up -d`.
- **Remove everything:** `docker compose down` keeps the data volumes; `docker compose down -v` deletes the metrics history and Grafana's database.
