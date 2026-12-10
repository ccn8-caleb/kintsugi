### Added

- **Policy rules: `exclude`.** A rule can leave out kinds, names or namespaces, with the same
  matching as `match`; Policy Studio edits it too. The `k8s-workload-labels` rule now excludes
  Flux's objects; a repository with its own copy of that rule keeps reporting them until it
  adds the same `exclude`.

### Fixed

- **`kintsugi-audit`: Terraform resource types that take no tags are skipped**, and the summary
  says how many, instead of each being reported as drift. Unknown types are still checked.
- **`kintsugi-audit`: labels from `kustomization.yaml` count.** `labels` and `commonLabels` apply
  to the files a kustomization includes, through overlays to their bases. A file built several
  ways only keeps the labels every way sets.
- **`kintsugi-audit`: generated and tool files are skipped.** Files whose leading comments say
  `DO NOT EDIT` are skipped with a warning, and `kind.x-k8s.io` configs like kustomize's.
