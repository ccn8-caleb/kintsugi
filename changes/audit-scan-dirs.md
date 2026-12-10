### Added

- **`kintsugi-audit`: `-k8s-dir` and `-terraform-dirs`** for repositories laid out differently
  from Kintsugi (defaults `gitops` and `infra,terraform`; `.` scans everything). A directory you
  name must exist and stay inside the repository, otherwise the CLI exits 2, so a typo can't give
  an empty, passing scan.
