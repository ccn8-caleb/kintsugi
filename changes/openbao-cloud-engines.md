### Added

- **`infra/openbao`: cloud secrets engines for other projects.** `baosetup -cloud-engines`
  downloads OpenBao's AWS and Azure secrets engine plugins at pinned, checksum-verified releases
  and mounts them. `-aws-root` and `-azure-root` read the engines' first credential from stdin and
  rotate it at once. `-consumer <project>` gives a project its own engine roles, policy and token,
  with credentials capped by `-consumer-ttl` (default 3h). See "Cloud credentials for other
  projects" in `infra/openbao/README.md`.
