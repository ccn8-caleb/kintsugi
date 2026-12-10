### Added

- **`kintsugi-demo`: the public demo's recorded API responses.** `go run ./cmd/kintsugi-demo
  -infra-nexus <checkout>` runs the real portal once against a throwaway database (created and
  dropped on the server in `DEMO_BUILD_DATABASE_URL`) with a synthetic organisation, seeded
  containers and host metrics, and real scans of infra-nexus, and writes every API response per
  role as files. It refuses a database that already has tables and any outgoing connection. See
  "Public demo build" in `portal/README.md`. The demo site itself isn't published yet.
