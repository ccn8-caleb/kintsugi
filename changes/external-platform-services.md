### Removed

- `infra/monitoring` and `infra/openbao`: the development monitoring stack (Grafana,
  Prometheus, cAdvisor, node-exporter) and OpenBao server are no longer part of Kintsugi. The
  portal reads the secret store and monitoring you already run;
  [`docs/platform-requirements.md`](../docs/platform-requirements.md) says what it needs from
  them. **Breaking:** if you ran either stack from a Kintsugi checkout, run it from elsewhere
  before upgrading, with the same Compose project name (`kintsugi-monitoring`,
  `kintsugi-openbao`) so its volumes are kept.

### Added

- Docs: `docs/platform-requirements.md`, what Kintsugi needs from a secret store (OpenBao or
  Vault KV v2, or AWS SSM, with metadata-only permissions), from monitoring (Grafana with the
  `kintsugi-containers` dashboard, fed by Prometheus and cAdvisor) and from Docker.
