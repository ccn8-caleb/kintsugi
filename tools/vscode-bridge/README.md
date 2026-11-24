# Kintsugi (VSCode extension)

Lets the Kintsugi portal hand work to VSCode, and brings the portal into VSCode:

- **Run a CLI command** (`Run in VSCode` in the command drawer). VSCode asks before running anything.
- **Write a template's generated files, or an approved policy change, into your repository** (`Open in VSCode` in the portal). You review every file first.
- **Insert a block at the cursor** (*Kintsugi: Insert block…*, the editor's context menu, or the ⤵ button on a block in the sidebar): answer the block's parameters and the portal's rendering is inserted, indented to the cursor. The message says where the block normally goes (for example *under metadata.labels*).
- **Policy problems in the editor**: open or save a Kubernetes YAML or Terraform file and the portal checks it against the repository's policy rules (`.kintsugi/policies`, the same rules audit scans use, for your host-default environment). Violations show as errors, drift as warnings, `info` rules as information, on the line of the labels or tags. *Kintsugi: Check this file against policy rules* runs it on demand. The file's text is sent to your portal (`kintsugi.portalUrl`) for this; turn it off with `kintsugi.checkPolicies`.
- **Propose rule changes from the editor**: edit a `.kintsugi/policies/<id>.yaml` file, then *Kintsugi: Propose this rule change for review* (button in the editor title). It becomes a draft in the portal's Policy Studio (or updates your open draft), and you can submit it right away. *Propose retiring this rule* on a rule in the sidebar does the same for a deletion. An admin approves it in the portal; *Open in VSCode* there writes the reviewed file back, and you commit it.
- **Kintsugi sidebar** (Activity Bar): the portal's templates, blocks (by category) and policy rules with their review state. Clicking a rule opens its `.kintsugi/policies` file; templates and blocks open in the portal.

## Install

```sh
cd tools/vscode-bridge
npm ci
npm run package                                  # builds kintsugi-bridge-<version>.vsix
code --install-extension kintsugi-bridge-0.6.0.vsix
```

Over **Remote-SSH**, run `code --install-extension` in a terminal of the remote window (or use *Extensions › … › Install from VSIX* there). The extension runs on the machine your workspace is on, so it writes into the remote checkout and reaches the portal from there.

## Signing in

The sidebar calls the portal as you. In the portal, open **Settings → Access tokens**, create a token, then run **Kintsugi: Sign in** (or use the button in the sidebar) and paste it. The token is checked against the portal, then kept in VSCode's secret storage (your OS keychain), never in settings. It carries your role; it can't manage users or tokens. **Kintsugi: Sign out** forgets it; revoke it in the portal when a machine is retired.

Links from the portal (`Open in VSCode`) don't need a sign-in: they carry their own one-time token.

## Settings

| Setting | Default | |
|---|---|---|
| `kintsugi.portalUrl` | `http://localhost:9500` | The portal, as seen from the workspace's machine. Files are only ever fetched from here. |
| `kintsugi.checkPolicies` | `true` | Check open manifests and Terraform against the policy rules on open and save (needs sign-in). |
| `kintsugi.repoRoot` | *(empty)* | Workspace folder to write into (name or absolute path). Empty: the only open folder, or you're asked. |

## Writing generated files

The same link lands **approved Policy Studio changes** (`.kintsugi/policies/<id>.yaml`, written or deleted): they were already reviewed in the portal, so every entry starts ticked. Commit the result; the portal marks the change landed once the repository it scans contains it.

`Open in VSCode` opens `vscode://concatn8.kintsugi-bridge/apply?generation=<id>&token=<one-time token>`. The extension then:

1. Fetches the files from `kintsugi.portalUrl` with the token. The token works once and only for 10 minutes; open the link again from the portal (*Generate again*) if it has expired.
2. Checks every path: relative, no `..`, nothing inside `.git`, and it must stay inside the repository folder even through symbolic links. Each file must match the checksum the portal recorded.
3. Shows a review: **new** files are ticked, **changed** files (your version differs) are only overwritten if you tick them, unchanged files are left alone. A **deleted** entry removes a file (used when a policy rule is retired). The diff button next to a file shows it (or compares it with your version).
4. After a final confirmation, writes everything as **one edit**: *Edit › Undo* reverts it.
5. Reports which files were written and skipped; the portal records it in the audit log.

## Security

Any web page can open a `vscode://` link, so:

- The portal address comes from the setting, never from the link, and redirects are refused, so the token can't be sent elsewhere.
- Nothing runs or is written without your confirmation.
- Paths are checked by the portal and again here.

## Development

```sh
npm test        # compile + unit tests (path checks, review, portal client against a fake portal)
```

The VSCode-facing code (`src/apply.ts`, `src/extension.ts`) has no automated tests; try it in VSCode after changes.
