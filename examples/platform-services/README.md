# Platform services for Kintsugi

A Docker Compose stack with the services Kintsugi reads, for when you don't already run them:

| Profile | Services | Gives the portal |
|---|---|---|
| `secrets` | OpenBao | The store layer of *Configs & Secrets*: a KV engine, a token that can only list entries and read their metadata, and an example entry |
| `monitoring` | Grafana, Prometheus, cAdvisor | Grafana links from *Platform Containers* and the *Overview*: the `kintsugi-containers` dashboard, fed by cAdvisor's per-container metrics |

What Kintsugi needs from each, if you'd rather use your own: [`docs/platform-requirements.md`](../../docs/platform-requirements.md).

It's for one host: plain HTTP published on `127.0.0.1` only, with OpenBao's unseal key on the same volume as its data. It's a good way to try Kintsugi or run it on a single machine, but it's not a production setup (see [Going further](#going-further)).

## Start

Needs Docker with Compose v2.

```sh
cd examples/platform-services
cp .env.example .env    # set GRAFANA_ADMIN_PASSWORD; COMPOSE_PROFILES picks the services
docker compose up -d
docker compose logs openbao-setup    # ends with "OpenBao is ready for Kintsugi."
```

- **OpenBao:** <http://127.0.0.1:8200>. The first start initializes it. The root token and recovery keys are saved in the `openbao-data` volume (`init.json`); the `bao` service below uses that token.
- **Grafana:** <http://localhost:3300>, user `admin`, the password from `.env`. The dashboard is under *Kintsugi → Docker containers*.

Every `docker compose up` runs the setup again: it adds only what's missing, and renews the portal's token.

## Point the portal at it

In `portal/.env` (with `npm run dev`, as in the [getting started](../../README.md#getting-started)):

```sh
SECRETS_BACKEND=openbao
OPENBAO_ADDR=http://127.0.0.1:8200
OPENBAO_TOKEN=          # docker compose exec openbao cat /openbao/file/portal-token
SECRETS_PREFIX=kintsugi/
GRAFANA_ROOT_URL=http://localhost:3300
```

Restart the portal. *Settings → Integrations* should show both as reachable, and *Configs & Secrets* lists `EXAMPLE_API_KEY` as *Not declared* (it's in the store, but nothing refers to it).

The token lasts a year after the last `docker compose up`. It can't read values.

**The portal container** (`portal/docker-compose.yml`, `--profile container`) can't reach `127.0.0.1` on the host. Connect OpenBao to the portal's network with `docker network connect portal_default kintsugi-openbao` and use `OPENBAO_ADDR=http://kintsugi-openbao:8200`. Grafana links work as they are, since browsers open them. The portal's Grafana check on *Settings → Integrations* only passes when `GRAFANA_ROOT_URL` also works from inside the container, for example behind a reverse proxy.

## Add your entries

The portal lists everything under `secret/kintsugi/`. It matches an entry to the names your repository and containers use by the last part of its path. Add and change entries with the `bao` CLI, as the store's admin:

```sh
docker compose run --rm bao kv put -mount=secret kintsugi/my-app/DATABASE_PASSWORD value=-
# type the value, then Ctrl-D: it isn't saved in your shell history
docker compose run --rm bao kv list -mount=secret kintsugi/my-app
```

Delete the example entry once you have your own: `docker compose run --rm bao kv metadata delete -mount=secret kintsugi/example/EXAMPLE_API_KEY`.

## Check it

`./smoke-test.sh` checks the running stack against what the portal needs:
- the portal token lists and reads metadata, and is refused values and paths outside `kintsugi/`;
- Grafana answers and has the dashboard with its `container` variable;
- cAdvisor's metrics reach Prometheus.

CI runs it on every pull request.

## Stop and remove

- `docker compose down` stops everything and keeps the data.
- `docker compose down -v` also deletes the volumes: every entry, the root token, the portal's token and Grafana's settings.

## Troubleshooting

- **cAdvisor restarts with `inotify_init: too many open files`:** the host's inotify limit is used up, often by kind clusters or other cAdvisors. Free some, or raise it: `sudo sysctl fs.inotify.max_user_instances=512`.
- **A port is taken:** set `OPENBAO_PORT` or `GRAFANA_PORT` in `.env`. When you change Grafana's, also set `GRAFANA_ROOT_URL` here and in the portal.
- **`openbao-setup` failed:** `docker compose logs openbao-setup` says which step. It's safe to rerun with `docker compose up -d`.

## Going further

- **Production secret store:** use TLS, a KMS or HSM seal (or Shamir keys held by people) instead of the static key, and backups. Keep the recovery keys from `init.json` somewhere other than this host.
- **More dashboards:** put Grafana dashboard JSON in `grafana/dashboards/`, and add scrape jobs for your apps to `prometheus/prometheus.yml`. node-exporter adds host metrics.
- **Kubernetes:** [infra-nexus](https://github.com/ccn8-caleb/infra-nexus) has OpenBao and kube-prometheus-stack as Flux modules.
