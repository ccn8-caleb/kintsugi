# 003 Kintsugi is versioned, and released with bh changelog

## Status

Decided (2026-12-10). Replaces the note in `CLAUDE.md` that Kintsugi has no version or changelog.

## Context

Until now Kintsugi had no version: like concatn8.com, it was deployed from `master` rather than released, and nothing said what a given `master` commit contained. The only version numbers were the VSCode bridge's (`tools/vscode-bridge/package.json`, 0.6.0) and npm's placeholder in `portal/ui/package.json`.

That stops working with the public demo (decision [002](002-the-public-demo-is-a-static-site-built-from-synthetic-and-public-data.md)). The demo is a build of one `master` commit that anyone can open, so visitors, and the owner comparing the demo with the running portal, need a name for what they are looking at, and a list of what changed since the last one.

The other concatn8 projects already have a way to do this. build-helpers and infra-nexus use `bh changelog`: every pull request into `development` adds a change file, and the release pull request into `master` turns them into the next version and its `CHANGELOG.md` entry, so nobody bumps a version or edits the changelog by hand, and parallel pull requests don't conflict.

## Criteria

- One version for what `master` ships (portal, CLI, demo), visible in the repository.
- Nobody writes the version or the changelog entry by hand, and two open pull requests never conflict over them.
- A push to `master` that isn't a new release is stopped before anything ships from it.
- The same flow as the other concatn8 projects, so it needs no new tooling or habits.

## Options

**A. Stay unversioned.** Nothing to do, but the demo and the portal can't say which build they are, and changes are only in git history.

**B. Hand-written version and changelog.** Every release pull request bumps a file and writes an entry. Works, but it's the step that gets forgotten, and parallel pull requests that touch the changelog conflict.

**C. `bh changelog`, as build-helpers and infra-nexus (chosen).** A `VERSION` file, a change file per pull request in `changes/`, the Prepare release workflow on the release pull request, and a version gate and tag on `master`.

## Decision

Option C:

- **`VERSION`** at the repository root holds the version. **`CHANGELOG.md`** has an entry per release, written by `bh changelog release`.
- **Every pull request into `development`** adds a change file to `changes/` (`changes/README.md`), checked in CI by `bh changelog check --base origin/development`. A change nobody will notice (a typo, CI only) can skip it with the `no changelog` label.
- **The release pull request** from `development` into `master` is prepared by `.github/workflows/release.yml`: the version and entry are written and committed to `development`. Every release bumps the patch number; a `minor` label bumps the minor number, for a milestone; a `maintenance` label releases with no change files.
- **Every push to `master` is a release.** CI's version gate fails if `VERSION` is already tagged on another commit, and once every job passes, the commit is tagged `v<version>`. Tags are never moved.
- **The first release is 0.7.0, with the public demo.** `VERSION` starts at 0.7.0 with no tag, so the first release pull request creates its entry without a bump.
- **The VSCode bridge keeps its own version** in its `package.json`, as it's packaged and installed separately. The Kintsugi version doesn't change it.

## Consequences

- **Better:** the demo and `master` have a version and release notes, and the change files make each pull request say what it changes for the person using Kintsugi.
- **Worse:** every pull request into `development` needs a change file or the `no changelog` label, and a release is a pull request with a workflow run, not only a merge.
- **Next:** show the version in the portal and the demo (for example in the footer or `/api/config`), from `VERSION`, so a visitor can tell which build they see.
- **Undo:** delete `VERSION`, `changes/`, `release.yml` and the CI jobs. Tags and `CHANGELOG.md` can stay as history.

## Input

On 2026-12-10 the owner asked for versioning: "yes, set up versioning with a decision record, with the demo we will set it to 0.7.0".

**[guess]** Why 0.7.0 rather than 0.1.0 wasn't given. Kintsugi has been built since 2026-11-22 and its VSCode bridge is at 0.6.0, so 0.7.0 places the first release after that history rather than at the start.
