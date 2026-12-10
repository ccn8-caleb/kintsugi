# Change files

Every pull request into `development` adds a file here describing its change for the person
running Kintsugi or using its CLI, VSCode bridge or demo. Name it after the change
(`pipeline-trends.md`), and use the sections of a changelog entry:

```markdown
### Changed

- **Portal: `SESSION_TTL` is now in hours.** **Breaking:** set `SESSION_TTL=12` instead of
  `SESSION_TTL=12h` before upgrading.
```

- The sections are `### Added`, `### Changed`, `### Deprecated`, `### Removed`, `### Fixed` and
  `### Security`, each with list items; nothing goes before the first heading.
- Start each item with the part it's about (Portal, `kintsugi-audit`, VSCode bridge, Demo,
  `infra/monitoring`, ...).
- **A change that needs the user to act says so** with **Breaking:** and what to change: a
  renamed setting, a migration to run, a policy file to update. In 0.x it can ship in a patch
  release, so the changelog is where users learn it.

Don't bump `VERSION` or add a `CHANGELOG.md` entry yourself. When the release pull request from
`development` into `master` opens, the Prepare release workflow runs `bh changelog release`: it
bumps the version, writes these files into the new `CHANGELOG.md` entry and deletes them. Merging
it tags the release `v<version>`. A pull request nobody will notice (a typo, CI) can skip the file
with the `no changelog` label; if a release has nothing else, the `maintenance` label on the
release pull request releases it anyway. A `minor` label makes it a milestone.
