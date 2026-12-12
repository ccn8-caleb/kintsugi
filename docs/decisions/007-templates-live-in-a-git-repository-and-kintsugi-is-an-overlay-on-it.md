# 007 Templates live in a Git repository, and Kintsugi is an overlay on it

## Status

Decided (2026-12-12): option C, with unfinished work kept in Kintsugi so it can be started on a phone and saved to Git from a computer. The template's form, text with a frame around each imported block, follows the owner's direction and is shown in a [mock-up](../design/mockups/template-editor.html). The owner's answers are at the end of *Decision*. This replaces the storage, versioning and review parts of [`template-builder.md`](../design/template-builder.md) (§2.3, §3.1's Template tab, §5, §7). Its rules for where a block goes, and its VSCode parts, stay.

## Context

Kintsugi keeps templates and their blocks in its own database. Each version is a row, with a status (draft, in review, published, deprecated), an author, a reviewer and a review note. The builder's History tab lists the versions and compares them.

That is a small copy of what GitHub and GitLab already do: branches, reviews, protected merges, history and diffs. The copy is weaker. There are no comments on a line, no checks before publishing and no link to the change that needed the template, and a template can't be used outside the portal that holds it.

Kintsugi has already made this choice once. Policy rules moved from the database to `.kintsugi/policies/*.yaml` ([`policy-studio.md`](../design/policy-studio.md), 2026-11-24). The portal and `kintsugi-audit` read the same files, and the VSCode extension writes changes into a checkout.

Most of what moving templates needs exists too:

- The built-in blocks are YAML files, with a parser that checks them.
- The rendering engine takes a template and its values, and knows nothing about the database.
- The VSCode extension shows a diff of each file, then writes it on confirmation.

The builder had a second problem when this was written: a template was stored as a list of blocks, so its Template tab showed no text. It could only be read in Output, with example values filled in, and only edited one block at a time, as an override. A list like that would also have made a poor file in Git, because a diff of it says little about what changed.

Constraints:

- **Security first** (`CLAUDE.md`): the portal reads from GitHub and can't change anything there ([decision 006](006-kintsugi-reads-repositories-pull-requests-and-ci-runs-from-github.md)).
- **Not only GitHub:** the owner named GitLab as well. Kintsugi's sync only supports GitHub.

## Criteria

- **One source of truth** for a template, its versions and who approved it.
- **No write access to repositories** for the portal.
- **Works with any Git host**, at least for reading and using templates.
- **The template is readable:** its text is what people see, edit and review, and the parts that came from a block can be recognised.
- **Building stays visual:** blocks, forms, live output and the policy check, without starting from an empty file.
- **Repeatable:** what a template generated can be generated again, even after the template changed.
- **Little new to run or learn.**

## Options

**A. Keep templates in the database.** Nothing to build. Kintsugi goes on growing its own version control, and every review feature people miss has to be written.

**B. Files in the repository, review in the portal.** How policy rules work today: draft and approve in the portal, then write the approved file through VSCode and commit it. Git holds the result, but a change is approved twice, once in the portal and again in the pull request that carries it.

**C. Files in the repository, review on the Git host (recommended, the owner's choice).** The builder edits a file. Saving writes it into a local checkout through VSCode, and the rest is an ordinary branch and pull or merge request. Merging publishes it. The portal stays read-only.

**D. C, and the portal opens the pull requests.** Saving works from any device, without VSCode. The portal then needs a token that can write to the repository that defines infrastructure, which makes it a target worth attacking, and needs code for each Git host. It can be added to C later, as an option that's off by default.

| | One source of truth | No write access | Any Git host | Saving from a phone |
|---|---|---|---|---|
| A. Database | Kintsugi | Yes | Not needed | Yes |
| B. Files, portal review | Git, with approvals in both | Yes | Yes | Draft only |
| **C. Files, host review** | **Git** | **Yes** | **Yes** | **Draft only** |
| D. Portal opens requests | Git | No | One at a time | Yes |

## Decision

**Option C.** Git owns templates, and Kintsugi is where they're built, tried and used.

**What moves to Git**

| Today in Kintsugi | Becomes |
|---|---|
| A template version (a row) | A folder, `.kintsugi/templates/<slug>/`, at a commit: `template.yaml` (name, inputs, example values, and where each file goes) and the files themselves, as text |
| A block version (a row) | `.kintsugi/blocks/<slug>.yaml` at a commit |
| Draft | A draft in Kintsugi until it's sent to Git, then a branch |
| Submit, request changes | A pull or merge request, and its review |
| Publish, by an admin | Merge, by whoever the host's branch protection allows |
| Deprecate, hide | `deprecated: true` in `template.yaml`, or deleting the folder |

**What stays in Kintsugi:** drafts that aren't in Git yet, the library, the builder, the form, the live output, the policy check, and the record of what was generated, by whom and with which values.

**The template is text, with frames**

![The Template tab in the mock-up: a file's text in an editor, with a labelled frame around each imported block](../design/mockups/template-editor.webp)

- **The Template tab is a text editor.** It shows each file as it is, with inputs as placeholders (`{{% .app %}}`), and any of it can be edited.
- **Adding a block inserts its text** where the block's placement rules say, without reformatting the rest of the file. A block that goes in several places is inserted in each. If the file already sets the same key to something else, the builder says so and changes nothing.
- **A frame marks what came from a block**, with the block's name and version. It stays until someone removes it, however much the text inside has changed. An edited block says *edited*, and can show the text it was imported with.
- **Removing** is either *Remove frame* (the text stays) or deleting the block with its text.
- **In the file, a frame is a pair of comments** around the text, so it shows in Git too. Generated files don't have them:

  ```yaml
            # kintsugi:block k8s-probes v1
            livenessProbe:
              httpGet:
                path: /live
                port: http
            # kintsugi:end k8s-probes
  ```

  JSON has no comments, so its frames are kept in `template.yaml` instead.
- **A block's settings are asked for once,** when it's added. After that, its text is edited.
- **On a phone or tablet** it's the same, in plain text fields, with each frame's buttons in a menu.

**How it works**

- **Reading.** The portal reads the files from the checkout it already reads policy rules from (`KINTSUGI_REPO_ROOT`), so it needs no token and works with any host. A file that doesn't parse is reported with its problem, and the rest still load.
- **Saving a draft.** *Save draft* keeps the work in Kintsugi's database, from any device, so a template started on a phone is there on a computer. A draft belongs to the person who made it. It has no versions, isn't offered for use, and remembers the commit it started from.
- **Sending it to Git.** On a computer, *Open in VSCode* sends the draft's files through the extension's existing review. The person commits with their own Git sign-in and opens the request, so Kintsugi never holds anyone's credentials. The library lists drafts that aren't in Git yet. Once the same files are in the portal's checkout, the draft is offered for removal.
- **If the template changed in Git meanwhile,** the builder says so when the draft is opened and shows the difference, and the extension's review shows it again before anything is written.
- **Blocks are copied in, not referred to.** A template holds its own text, so changing or deleting a block never changes a template, and neither does upgrading Kintsugi. The frame's version says when a newer one exists.
- **Checking a change.** A new `kintsugi-audit templates` command renders every template with its example values and runs the policy check. In CI it fails on a broken template, and reports which generated files a change affects, which is easy to miss in a diff when an input is used in several places.
- **Generating.** Each generation keeps the commit and a copy of the template it used, so *Generate again* doesn't depend on the repository's history.
- **The other tabs stay.** History lists the commits that changed the file instead of database versions, and can compare them as it does now. Submit, Publish and Request changes go.

**The owner's answers (2026-12-12)**

1. **Review** happens on the Git host (C), not in the portal.
2. **The templates' repository** is the infrastructure repository people generate files into, with a setting for a different checkout if policy rules are kept elsewhere.
3. **Phones** can build a template and save it as a draft in Kintsugi. It goes to Git later, from a computer.
4. **The editor came first,** on today's database, for 0.7.3.
5. **Policy rules** should lose their portal review too, later and in their own record.

## Consequences

- **Better:**
  - One history, one review and one place that says who approved a template, with comments and checks Kintsugi doesn't have to build.
  - A template can be read and reviewed as the file it produces, and still shows which blocks it was built from.
  - A template can change in the same pull request as the module it describes.
  - Templates survive losing the portal's database, and several portals can share them.
- **Worse:**
  - A fix to a block doesn't reach the templates that already use it. The frames show which ones do, but each is updated by hand.
  - A block's settings can't be changed through its form after it's added.
  - Publishing needs VSCode or a manual copy, and knowing how to open a pull request. Today an operator needs neither.
  - Work started on a phone waits in Kintsugi until someone sends it from a computer. Until then, the database holds the only copy.
  - Who may publish is set on the Git host, so Kintsugi's admin role no longer decides it, and its audit log no longer records it.
  - A merged template appears once the portal's checkout is updated. How that checkout is kept current is up to the deployment, as it is for policy rules.
- **Next,** each step its own pull request, for 0.8.0 unless noted:
  1. The text editor with frames, on today's database, converting existing templates to text. Done for 0.7.3 (#37).
  2. Read blocks and templates from the repository, shown beside the database ones.
  3. Send a draft to the repository through VSCode, and export the existing templates the same way.
  4. `kintsugi-audit templates`, and a CI example for GitHub and GitLab.
  5. History from Git commits.
  6. Remove the in-app review and versions, but not drafts, once the existing templates are exported. Past generations are kept.
- **Undo:** until step 6 the database templates still work, so stopping is a matter of not going on. After it, the files can be imported again.

**[guess: confirm before building]**
- `kintsugi-audit`, Flux and other tools that read the repository have to skip `.kintsugi/templates`: a file with placeholders isn't valid YAML or Terraform until it's filled in.
- Listing the commits of a file needs the checkout's `.git` folder where the portal runs. A deployment that mounts only the files would have no History until it mounts that too.

## Input

On 2026-12-12, after the builder got its version history, the owner said: "I'm thinking that some of this work for the template builder is better housed in GitHub or GitLab than inside the app. It is nice to have versioning for the templates, but maybe the proper way to implement this is as a overlay on a repository?" The owner then asked for this draft.

On the Template tab, the same day: "Why is the template tab void of the actual template? No text editor to show what is there". Offered text with blocks as plain snippets, the owner answered: "I think the point is that the template editor is supposed to show you which parts are the blocks you imported into the template. They keep the frame until you delete it, so even if the block is much different than how it started there is still a trace of it on the template editor". The mock-up shows that, and the owner asked for it to be kept with this record.

On phones, the same day: "Phones should be able to build templates, and ideally they could push the template changes as a git commit but that would require kintsugi to run with someone's git credentials on their phone. So perhaps saving changes made on the phone to Kintsugi's database and then allowing them to push to git from their desktop or laptop". That became the drafts under *How it works*.
