# Design: Template Builder

**Status:** phases 1–2 implemented, the builder reworked into tabs (§3.1) with the template's text in an editor (§4.4); phase 3 (repo write via the VSCode extension) next · **Owner:** portal · **Last updated:** 2026-12-12

An in-portal builder for infrastructure templates. Authors assemble reusable **blocks** (fragments of Terraform, Kubernetes, CI/CD and configuration files) in a VSCode-like editor by drag and drop. Users fill in a form, preview the result, and have the files **written into their local repository** through the Kintsugi VSCode extension.

## Decisions so far

| Question | Decision |
|---|---|
| Where generated files go | Written into the user's local checkout via the VSCode bridge extension (a `.zip` download is the fallback when the extension isn't installed) |
| How blocks combine | **Fragments**: blocks merge *into* files (e.g. a liveness probe into a Deployment's container, an S3 bucket into `main.tf`), not only whole files |
| Inputs | Templates declare typed **parameters**; users fill a generated form and see a live preview |
| Who can change templates | **Operators draft, admins publish.** Published versions are immutable |
| CI system | **GitHub Actions only** (`gha-yaml`) |
| Existing repo files | **New files only** for the first release; an existing file is shown as a full diff to accept or skip (§6). Merging into existing files stays in phase 4 |
| Visibility | All published templates are visible to every signed-in user (no team scoping yet) |
| Starter blocks | Drafted as part of phase 1, for review (`portal/internal/templates/starter/`) |
| Example values | Added during phase 1: each template stores example parameter values. The composer previews with them, and publishing requires the template to render cleanly with them |

---

## 1. Concepts

```
Block            a reusable fragment: text + parameters + where it goes ("placement")
  └─ version     blocks are versioned; a published version never changes

Template         a set of files; each file is an ordered list of block instances
  ├─ parameters  the form users fill in (app name, environment, replicas…)
  └─ file        path pattern (e.g. gitops/apps/{{% .app %}}/deployment.yaml) + format
       └─ block instance   a pinned block version + parameter bindings
                           (+ optional placement narrowing, + optional text override)

Generation       one use of a template: parameter values → rendered files → applied to a repo
```

Examples of blocks:

| Block | Format | Placement |
|---|---|---|
| Kubernetes Deployment | Kubernetes YAML | adds a document |
| Liveness/readiness probes | Kubernetes YAML | merges into `spec.template.spec.containers[*]` of a Deployment |
| Standard labels (`app.kubernetes.io/part-of`, `kintsugi.tier`) | Kubernetes YAML | merges into `metadata.labels` of every document |
| S3 bucket with encryption | Terraform HCL | appends top-level blocks |
| Required tags | Terraform HCL | merges `tags` into matching `resource` blocks |
| GitHub Actions build job | Workflow YAML | merges into `jobs` |
| Cache step | Workflow YAML | appends to `jobs.<id>.steps` |

---

## 2. User flows

### 2.1 Author a block (operator)

1. **Templates → Blocks → New block.** Choose category and format.
2. Write the fragment in the editor (Monaco: the editor component from VS Code, with syntax highlighting and validation for the format).
3. Declare its parameters (name, type, default, validation), and reference them in the text.
4. Choose a placement: *add as new document/blocks*, or *merge into…* with a target selector (see §4).
5. **Preview** renders the block against a sample file and shows errors inline.
6. Save as **draft**, then **submit for review**.

### 2.2 Compose a template (operator)

1. **New template**; add files (path pattern + format).
2. Write its text, or drag blocks from the **palette** onto it. A fragment block goes into every place in the file that it fits.
3. For each block, bind its settings to the template's inputs or to fixed values.
4. Edit the text freely: what each block added stays framed (§3.1).
5. The **policy panel** runs the portal's audit rules (required tags and labels) against the generated output, so problems show up before anyone uses the template.
6. Save as draft, then submit for review.

### 2.3 Review and publish (admin)

Admins see submitted drafts with a diff against the previous published version and the preview output. **Publish** freezes that version. **Request changes** returns it to draft with a comment. Admins can also **deprecate** a version: it stays usable by existing references but is hidden from new use.

### 2.4 Use a template (any signed-in user)

1. Pick a published template and fill in the form (generated from its parameters, validated as you type).
2. Preview the files, plus any policy findings.
3. **Write to my repo**: the portal records the generation and opens a `vscode://` link. The extension fetches the files, shows a review (new and changed files, with diffs), and writes them on confirmation (§6).
4. If the extension isn't installed, a **Download .zip** button gets the same files.

---

## 3. Screens (wireframes)

### 3.1 Template builder

One page (`/templates/edit`) with four tabs. Switching tabs, saving, a review step or opening another version never reloads it, and what's typed stays, saved or not. The tab is in the address (`#history`), so a link can open one: *Review* in the library opens History.

| Tab | Holds |
|---|---|
| **Template** | Name, description, and the text of each file in an editor. What a block added has a frame around it, with its name and version (§4.4) |
| **Inputs** | The parameters people fill in, and the example values the output is generated with. The tab shows how many there are |
| **Output** | The generated files, problems and the policy check. The tab shows the number of problems. On screens over 1280px it also sits beside Template and Inputs, when *Output beside* is on |
| **History** | Every version, and a diff between any two, or with the unsaved changes on screen: the definition (the inputs, and the files' text with comment lines where each block starts and ends) or the generated files. It starts against the last released version, which is what a reviewer needs (§2.3) |

**Adding a block:** press *+* or drag it onto the text. A dialog asks for its settings, filled in with the template's inputs of the same name; *Ask for it* makes a setting an input of the template. The server then puts the text where the block's placement says, so a probe lands inside the container. A block of another format starts a new file.

**Frames** stay however much the text in them changes, until someone presses *Remove frame* (the text stays) or ✕ (the text goes too). An edited block says so, and *Show original* compares it with what was added. A newer published version of the block is mentioned in its frame.

**Undo and redo** (↶ ↷, Ctrl+Z, Ctrl+Shift+Z or Ctrl+Y) cover everything on the page except the slug: text, frames, files, inputs and example values. Typing without a pause is one step. Undoing a change made on another tab opens that tab. Steps survive a save, and end when another version is opened or the page is left.

**Tablets and phones:** below 1100px the block palette is a sheet opened by *Add block*, so nothing needs dragging. On touch screens and phones the text is in plain text areas, one per stretch between frames, because Monaco doesn't support touch keyboards. The block editor is still view-only on phones.

History needs no API of its own: the versions come from `GET /api/v1/templates`, so viewers see the released ones. The first build was one long page with a separate inspector column, as sketched here:

```
┌───────────────────────────────────────────────────────────────────────────────────────────┐
│ Templates / web-service  v3 (draft)        [Preview as user] [Save] [Submit for review]   │
├───────────────┬───────────────────────────────────────────────────┬───────────────────────┤
│ BLOCKS   [🔍] │ FILES                                             │ INSPECTOR             │
│               │ ▾ gitops/apps/{{% .app %}}/                       │ Block: Liveness probe │
│ ▾ Kubernetes  │    deployment.yaml   ●3 blocks                    │ v2 · Kubernetes YAML  │
│   Deployment  │    service.yaml      ●2 blocks                    │                       │
│   Service     │    kustomization.yaml●1 block                     │ Placement             │
│ ⋮ Probes   ⠿──┼──▶ ┌─ deployment.yaml ─────────────────────────┐  │  into Deployment/web  │
│   Labels      │    │ apiVersion: apps/v1                       │  │  containers[*]        │
│   HPA         │    │ kind: Deployment          ┆ Deployment    │  │                       │
│ ▾ Terraform   │    │ metadata:                 ┆               │  │ Parameters            │
│   S3 bucket   │    │   name: web               ┆               │  │  path   = /healthz    │
│   Tags        │    │   labels: …               ┆ Labels        │  │  port   ← .port       │
│ ▾ CI/CD       │    │ spec:                     ┆               │  │  period = 10          │
│   Build job   │    │   …                       ┆               │  │                       │
│   Cache step  │    │       livenessProbe:      ┆ Probes  ◀sel  │  │ [Override text…]      │
│ ▾ Config      │    │         httpGet: …        ┆               │  │ [Remove from file]    │
│               │    └───────────────────────────────────────────┘  ├───────────────────────┤
│               │                                                   │ POLICY  ✓ 4 pass      │
│ [+ New block] │                                                   │         ⚠ 1 drift     │
├───────────────┴───────────────────────────────────────────────────┴───────────────────────┤
│ TEMPLATE PARAMETERS   app (string, required, ^[a-z][a-z0-9-]{1,40}$) · port (int, 8080) ·  │
│                       env (enum: development|staging|production) · replicas (int, 2)  [+]  │
└───────────────────────────────────────────────────────────────────────────────────────────┘
```

- **Drag and drop** uses the browser's native drag-and-drop. Every drag action also has a keyboard path: **+** next to each block.
- The sketch's read-only center pane, the inspector and per-block overrides are gone: the template's text is edited directly (2026-12-12).

### 3.2 Use template

```
┌───────────────────────────────────────────────────────────────────────────────┐
│ web-service v3 · "Non-root web service with probes, HPA and CI"               │
├──────────────────────────────┬────────────────────────────────────────────────┤
│ app        [ payments-api  ] │ ▸ gitops/apps/payments-api/deployment.yaml  new │
│ env        [ staging     ▾ ] │ ▸ gitops/apps/payments-api/service.yaml     new │
│ port       [ 8080          ] │ ▸ .github/workflows/payments-api.yml        new │
│ replicas   [ 2             ] │                                                │
│                              │ Policy: ✓ all required labels and tags present │
│                              │                                                │
│ [Write to my repo ↗]  [Download .zip]                                         │
└───────────────────────────────────────────────────────────────────────────────┘
```

---

## 4. Rendering and merging

All rendering and merging happens **on the server, in Go**. That gives one implementation used by preview, publish validation and generation, it's testable, and the browser and extension never re-implement merge logic.

```
parameters ──validate──▶ render each block's text ──parse──▶ merge into its file ──▶ validate output ──▶ policy check
            (schema)      (text/template, strict)  (per format) (placement rules)   (parse + lint)      (audit rules)
```

### 4.1 Parameters

- **Schema:** a JSON Schema subset, stored in the existing `parameters_schema` column. Supported: `string` (with `pattern`, `minLength`, `maxLength`), `integer`, `number`, `boolean`, `enum`, `default`, `description`, `title`, `required`. The form is generated from it.
- **Template engine:** Go's `text/template` with the delimiters **`{{%` … `%}}`**. The usual `{{ }}` would collide with GitHub Actions (`${{ github.sha }}`) and Helm. `[[ ]]` would collide with Bash in CI scripts.
  - Rendering is strict: any missing parameter is an error.
  - Only a small allow-list of functions is available: `quote`, `yamlString`, `hclString`, `lower`, `upper`, `default`, `join`.
  - Conditionals (`{{% if .ingress %}}`) let one block cover optional pieces.
- **Escaping:** parameter values are validated against their schema before rendering, and every fragment must parse after rendering. A value that breaks the YAML or HCL structure therefore fails with an error naming the block and line; it can't silently produce a different structure.

### 4.2 Placement by format

A block's **placement** says where its rendered fragment goes. A block instance in a template may *narrow* it (e.g. choose which Deployment) but not change its mode.

**YAML** (Kubernetes manifests, GitHub Actions workflows, Compose, generic YAML/JSON). Edited as a node tree with `go.yaml.in/yaml/v3`, which keeps key order and comments.

```jsonc
{ "mode": "document" }                                  // add the fragment as new document(s)
{ "mode": "merge",                                      // merge into existing documents:
  "select": { "kind": "Deployment" },                   //   which documents (kind/name/apiVersion; omit = all)
  "path": "spec.template.spec.containers[*]",           //   where inside them; [*] = every item, [name=web] = one
  "strategy": "merge" }                                 //   merge | append | replace
```

Merge rules:
- **Maps** are deep-merged.
- **Lists of objects with a `name` key** are merged by `name`, like Kubernetes strategic merge for containers, ports and env.
- **Other lists** are appended.
- **Two blocks setting the same scalar to different values is an error** unless the later block's placement says `"strategy": "replace"`. Block order is the order in the file.

**Terraform HCL.** Edited with `hclwrite` from HashiCorp's HCL library, which preserves formatting and comments.

```jsonc
{ "mode": "append" }                                    // add top-level blocks (resource, module, variable, output, locals…)
{ "mode": "into", "address": "resource.aws_s3_bucket.*" } // merge the fragment's body into matching blocks:
                                                          //   attributes are set (object attributes such as tags are key-merged),
                                                          //   nested blocks (lifecycle, versioning…) are appended
```

**Dockerfile** (phase 4): `{ "mode": "append", "stage": "runtime" }` or `{ "mode": "before", "instruction": "CMD" }`.

**Key-value config** (`.env`, `.properties`; phase 4): `{ "mode": "keys" }`. Keys are merged, and a duplicate key with a different value is an error.

### 4.3 Validation

On every preview, and required to pass before publishing:

1. Every file parses in its format.
2. **Policy check:** the existing audit scanner (`internal/audit`) runs on the generated files in memory, using the same rules as repository scans. It needs a small refactor to read from an in-memory file system instead of disk. A template that generates untagged Terraform resources shows the same drift or violation a repository scan would.
3. **Later:** schema validation of Kubernetes manifests (kubeconform-style, against bundled schemas) and `terraform validate`-style checks.

### 4.4 Files as text

A template's file is its text, with placeholders, plus a list of frames. A frame is a range of lines with the block it came from and the text the block added:

```jsonc
{
  "path": "gitops/apps/{{% .app %}}/app.yaml",
  "format": "k8s-yaml",
  "text": "apiVersion: apps/v1\nkind: Deployment\n…",
  "frames": [
    { "block": "<template_blocks.id>", "slug": "k8s-deployment", "name": "Deployment (non-root)", "version": 1,
      "start": 0, "end": 42,          // lines, 0-based, end not included
      "original": "apiVersion: …" }   // what it added, to compare with
  ]
}
```

- **Generating a file** fills in the placeholders and checks that the result parses. Frames play no part, and don't pin blocks: deleting a block version leaves the templates that used it as they are.
- **Adding a block** (`internal/templates/text.go`) uses the placement rules of §4.2, but only inserts or replaces the lines the block changes; every other line, its comments and spacing stay as written. The placeholders are swapped for plain words while the file is parsed. Settings are filled in once: fixed values become text, and inputs stay placeholders.
- **Frames nest** (a probe inside a Deployment) and never overlap partly.
- **JSON files** are edited as text only: a block can't be merged into one.
- **Versions saved before this** hold a list of blocks (§5) and still generate exactly what they did. `?as=text` converts one to text when the builder opens it, and saving stores the text. Anything that can't be converted is listed above the editor.

---

## 5. Data model

The existing, unused `template_snippets` table becomes the **blocks** table: renamed to `template_blocks` for clarity and extended. The rest is new. **Each row is one version** (the pattern `template_snippets` already uses with `UNIQUE (…, version)`): editing a published version creates a new draft row.

```sql
-- 008_template_builder.sql (sketch)
ALTER TABLE template_snippets RENAME TO template_blocks;
ALTER TABLE template_blocks
  DROP CONSTRAINT template_snippets_category_check,
  ADD  CONSTRAINT template_blocks_category_check
       CHECK (category IN ('kubernetes', 'terraform', 'cicd', 'dockerfile', 'config')),
  ADD COLUMN slug        TEXT,             -- stable identity across versions, e.g. "k8s-liveness-probe"
  ADD COLUMN format      TEXT NOT NULL DEFAULT 'yaml'
       CHECK (format IN ('yaml', 'k8s-yaml', 'gha-yaml', 'hcl', 'dockerfile', 'keyvalue', 'json')),
  ADD COLUMN body        TEXT NOT NULL DEFAULT '',      -- the fragment (replaces sections[])
  ADD COLUMN placement   JSONB NOT NULL DEFAULT '{"mode":"document"}',
  ADD COLUMN requires    TEXT[] NOT NULL DEFAULT '{}',  -- slugs of blocks that must be present (probe → deployment)
  ADD COLUMN status      TEXT NOT NULL DEFAULT 'draft'
       CHECK (status IN ('draft', 'in_review', 'published', 'deprecated')),
  ADD COLUMN review_note TEXT,
  ADD COLUMN created_by  TEXT, ADD COLUMN reviewed_by TEXT, ADD COLUMN published_at TIMESTAMPTZ;
-- sections JSONB is dropped once body is in use; UNIQUE becomes (slug, version).

CREATE TABLE templates (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  slug TEXT NOT NULL, version INT NOT NULL,
  name TEXT NOT NULL, description TEXT,
  status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','in_review','published','deprecated')),
  parameters_schema JSONB NOT NULL DEFAULT '{}',
  composition JSONB NOT NULL,          -- files → ordered block instances (pinned block IDs, bindings, overrides)
  review_note TEXT, created_by TEXT, reviewed_by TEXT, published_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE (slug, version)
);

CREATE TABLE template_generations (       -- built in migration 011
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  template_id UUID NOT NULL REFERENCES templates(id),  -- the exact published version used
  parameters JSONB NOT NULL,            -- values after defaults (kept)
  files JSONB NOT NULL,                 -- manifest [{path, format, sha256, size}] (kept)
  contents JSONB,                       -- [{path, content}]; NULL once contents_expires_at (24 h) passes
  contents_expires_at TIMESTAMPTZ NOT NULL,
  created_by TEXT NOT NULL,
  token_hash TEXT UNIQUE,               -- one-time token the extension uses (hash only, like invites)
  token_expires_at TIMESTAMPTZ,         -- 10 min to fetch; the same token then reports "applied"
  fetched_at TIMESTAMPTZ, applied_at TIMESTAMPTZ, applied_summary JSONB,
  regenerated_from UUID REFERENCES template_generations(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
```

**Retention:** the record is permanent; only `contents` expire. Rendering is deterministic, so **Generate again** re-renders the same template version with the stored parameters and reports whether the files are identical (by SHA-256).```

**Why `composition` is JSONB rather than join tables:** a published version is immutable and always read and copied as a whole. One validated document keeps versioning atomic, and "edit → new draft" is a row copy. Its shape is checked by the server on every save. Files are now text and frames (§4.4); versions saved before that look like this:

```jsonc
{
  "files": [
    {
      "path": "gitops/apps/{{% .app %}}/deployment.yaml",
      "format": "k8s-yaml",
      "blocks": [
        { "block": "<template_blocks.id>", "bind": { "name": "{{% .app %}}", "replicas": "{{% .replicas %}}" } },
        { "block": "<id>", "bind": { "port": "{{% .port %}}" }, "select": { "name": "{{% .app %}}" } },
        { "block": "<id>", "override": "…custom text…" }
      ]
    }
  ]
}
```

---

## 6. Writing into the repository (VSCode bridge)

Today the extension handles a single URI (`/terminal?cmd=…`) and asks for confirmation before running the command. Generated files can't travel in a URI (length limits, and they'd end up in browser history), so the extension fetches them from the portal:

```
Portal                                   Browser                    VSCode extension
  │ POST /api/v1/templates/{id}/generate   │                          │
  │  → generation row + one-time token     │                          │
  │ ───────────────────────────────────────▶ open vscode://concatn8.kintsugi-bridge/apply?generation=<id>&token=<t>
  │                                        │ ────────────────────────▶│
  │ ◀──── GET /api/v1/generations/{id}/files  (Authorization: Bearer token; single use, 10 min) ┤
  │ ───── {template, version, files[]} ──────────────────────────────────────────────────▶│
  │                                        │                          │ review: new / changed / unchanged,
  │                                        │                          │ diffs (vscode.diff), confirm
  │                                        │                          │ write as one undoable WorkspaceEdit
  │ ◀──── POST /api/v1/generations/{id}/applied {written, skipped} ─────────────────────┤
  │  → audit log "template.applied"                                   │
```

**Security**, because any web page can open a `vscode://` link:

- **The portal address comes from extension settings,** never from the link. `kintsugi.portalUrl` is required, and the extension only talks to that origin. A malicious link can't make it fetch files from somewhere else.
- **Tokens are one-time, short-lived and stored hashed** (the same pattern as invitations). They are useless once fetched.
- **Paths are checked on both sides:** relative paths only, with no `..` and no absolute paths. They are resolved inside the chosen workspace folder; anything outside is rejected.
- **Nothing is written without confirmation.** The review always lists every file. Existing files are shown as a diff and are only overwritten if the user ticks them.
- **Writes are one `WorkspaceEdit`,** so a single *Undo* reverts the whole generation.

**Target folder:** the workspace folder containing the Kintsugi repository. The `kintsugi.repoRoot` setting picks one, and if several folders are open the extension asks.

**Changing existing files** (phase 4), e.g. adding a new app to an existing `kustomization.yaml`'s `resources`. Only the extension can read local files. The proposed flow: with the user's consent, the extension uploads the current contents of the target files; the server merges blocks into them with the same engine; the review shows the resulting diff. Until then, generated files are new files, and an existing file is shown as a full-file diff to accept or skip.

---

## 7. Permissions and audit

| Action | viewer | operator | admin |
|---|:-:|:-:|:-:|
| Browse and use published templates (generate, write to own repo) | ✓ | ✓ | ✓ |
| Create and edit drafts, submit for review | | ✓ | ✓ |
| Publish, request changes, deprecate | | | ✓ |

Every state change writes an audit log entry: `template.draft.save`, `template.submit`, `template.publish`, `template.deprecate`, `template.generate`, `template.applied`. Generations keep the exact parameters and output, so it's always possible to see what a template produced and for whom.

---

## 8. Front end

- **Editor:** [Monaco](https://microsoft.github.io/monaco-editor/) (MIT), the VS Code editor component. It provides the same keybindings and multi-cursor editing, plus syntax highlighting for YAML, HCL, JSON and Dockerfile, and inline error markers fed from the server's validation. It's a few MB, so it's loaded only on the builder pages, with its workers bundled by Vite. Optionally, `monaco-yaml` adds schema-driven completion for Kubernetes and GitHub Actions YAML (phase 4).
- **Pages:** `/templates` (library: browse, search, use), `/templates/<slug>` (use), `/templates/<slug>/edit` (composer), `/templates/blocks/<slug>/edit` (block editor), `/templates/review` (admin queue). The current static *Template Catalog* page is replaced.
- **Rendering stays server-side.** The browser sends the composition and parameters to `POST /api/v1/templates/preview` and displays the result, with a short debounce while typing.

---

## 9. API sketch

```
GET    /api/v1/template-blocks?category=&status=        list (latest version per slug)
POST   /api/v1/template-blocks                          create draft            (operator)
GET    /api/v1/template-blocks/{id}
PUT    /api/v1/template-blocks/{id}                     update draft            (operator; drafts only)
POST   /api/v1/template-blocks/{id}/submit|publish|request-changes|deprecate
POST   /api/v1/template-blocks/{id}/new-version         copy into a new draft

(same set for /api/v1/templates)

GET    /api/v1/templates[/{id}]?as=text                 files as text and frames, also in versions saved as a list of blocks (§4.4)
POST   /api/v1/templates/add-block                      {file, block, bind} → the file with the block's text and frame, or 422 with the problem per setting (operator)
POST   /api/v1/templates/preview                        {composition|templateId, parameters} → files, errors, policy findings
POST   /api/v1/templates/{id}/generate                  {values} → generation record + vscode:// link (one-time token) + zip URL + policy
GET    /api/v1/generations[?all=1]                      own generations (admins: everyone's with all=1)
GET    /api/v1/generations/{id}                         record (creator or admin)
GET    /api/v1/generations/{id}/zip                     download fallback (session; 410 once contents expired)
POST   /api/v1/generations/{id}/regenerate              same version + stored parameters → new generation, {identical, differences}
GET    /api/v1/generations/{id}/files                   extension fetch (Bearer one-time token, no session)
POST   /api/v1/generations/{id}/applied                 extension report {written, skipped} (same token)
```

---

## 10. Phases

| Phase | Delivers | Notes |
|---|---|---|
| **1. Engine** | Migration; render + merge engine for **Kubernetes YAML, workflow YAML and Terraform HCL**; validation and policy check on in-memory files; block and template CRUD with versions and the review workflow; preview API | Most of the risk lives here, so it comes first, with extensive fixture tests (one fixture per placement rule and conflict case) |
| **2. Builder UI** | Library, block editor, composer (palette, drag and drop, inspector, live preview, policy panel), parameter form, review queue | Monaco integration |
| **3. Repo write** | Generations, extension `apply` flow with review/diff/undo, `.zip` fallback, audit entries | Extension settings `kintsugi.portalUrl` and `kintsugi.repoRoot`. Backend done (migration 011, `/api/v1/generations`); extension `apply` done (`tools/vscode-bridge` 0.2.0); Use page next |
| **4. Extend** | Dockerfile and key-value formats; merge into existing repo files; Kubernetes schema validation; "newer block version available" for templates; seed library of blocks | |

---

## 11. Resolved questions

1. **CI system:** GitHub Actions only.
2. **Existing repo files:** new files only for the first release.
3. **Initial blocks:** a starter set is drafted in phase 1 for review.
4. **Visibility:** everyone; a `team` column can be added later.
