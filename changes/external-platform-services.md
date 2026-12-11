### Removed

- `infra/monitoring` and `infra/openbao`: the owner's development monitoring stack (Grafana,
  Prometheus, cAdvisor, node-exporter) and OpenBao server are no longer part of Kintsugi.
  **Breaking:** if you ran either stack from a Kintsugi checkout, run it from elsewhere before
  upgrading, with the same Compose project name (`kintsugi-monitoring`, `kintsugi-openbao`) so
  its volumes are kept. Or switch to `examples/platform-services` (new volumes; your entries
  and Grafana settings don't carry over).

### Added

- Docs: `docs/platform-requirements.md`, what Kintsugi needs from a secret store (OpenBao or
  Vault KV v2, or AWS SSM, with metadata-only permissions), from monitoring (Grafana with the
  `kintsugi-containers` dashboard, fed by Prometheus and cAdvisor) and from Docker.
- `examples/platform-services`: a Docker Compose stack with OpenBao (a metadata-only token
  for the portal) and Grafana, Prometheus and cAdvisor (the `kintsugi-containers` dashboard),
  for trying Kintsugi without your own. Each is a profile, so you start only what you lack;
  CI checks it against the portal's requirements.
