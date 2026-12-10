### Fixed

- **`infra/openbao`: tokens last a year, as documented.** OpenBao capped the portal's and the
  consumers' periodic tokens at the token mount's 32-day maximum, so they expired after 32 days
  unless `baosetup` ran again in time. `baosetup` now raises the mount's maximum lease to a year
  before issuing or renewing them. Run `go run ./cmd/baosetup` once (with your usual flags) to
  renew existing tokens to a full year.
