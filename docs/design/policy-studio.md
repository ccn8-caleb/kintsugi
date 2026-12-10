# Policy Studio: audit rules as repo YAML, reviewed in the portal

> **Status:** Built (Phase 4) · **Decided:** 2026-11-24 · **Related:** [`portal-roadmap.md` §10](./portal-roadmap.md) · [`template-builder.md`](./template-builder.md) (review workflow, VSCode bridge)

## Decisions

| Question | Decision |
|---|---|
| Source of truth | **`.kintsugi/policies/*.yaml` in the repository.** The portal and `kintsugi-audit` both read rules from the checkout they scan, so a rule behaves the same everywhere and Git holds its history. The `policy_rules` table is retired. |
| Change control | **Like templates: operators draft, admins approve,** in the portal's Policy Studio. Approval does not change the repo by itself: the approved YAML is written into the user's checkout through the VSCode bridge (as with template generations) and committed. |
| What a rule can check | Required keys, **per-key value constraints** (one of a list, or a regex), and a **resource matcher** (kinds / resource types, name glob, namespace or Compose project). No expression language yet. |
| Template delete/hide | Drafts and never-used versions can be **deleted**; published versions that generations used can only be **hidden** from the library (§6). |

## 1. Rule file format

One rule per file, named after its id: `.kintsugi/policies/<id>.yaml`. A JSON Schema (`.kintsugi/policies/schema.json`) ships with the rules so VSCode's YAML extension validates them while editing.

```yaml
# yaml-language-server: $schema=./schema.json
apiVersion: kintsugi/v1
kind: PolicyRule
id: k8s-workload-labels          # = file name; lowercase, digits, hyphens
description: Workloads must say which product they belong to
scope: k8s_label                 # terraform_tag | k8s_label | docker_label | fleet_alignment
environment: all                 # "all" or an environment slug (Settings → Environments)
severity: warn                   # info | warn | block (block fails the scan)
enabled: true
match:                           # optional; every listed condition must hold
  kinds: [Deployment, StatefulSet]   # k8s kind, or Terraform resource type ("aws_*" globs)
  names: ["api-*"]                   # glob on the resource name
  namespaces: [shop]                 # k8s namespace, or Docker Compose project
exclude:                         # optional; skips what match selects when every listed condition holds
  kinds: [Kustomization, GitRepository]
require:
  - key: app.kubernetes.io/part-of
  - key: kintsugi.tier
    oneOf: [app, data, edge, observability]
  - key: app.kubernetes.io/version
    pattern: '^v\d+\.\d+\.\d+$'
```

Evaluation per matched resource: a missing key or a value outside `oneOf`/`pattern` fails the rule (violation for `block`, drift otherwise). Terraform values are checked only when they are static strings; a key whose value comes from a variable or function is reported as drift ("can't be verified statically"), never as a violation. A finding records the rule's **revision** (SHA-256 of its file, first 12 hex) so history shows which version produced it.

A file that does not parse or fails validation is skipped and reported as a scan warning naming the file and the problem; the other rules still run.

## 2. Where rules are read

- **Portal scans** read `<KINTSUGI_REPO_ROOT>/.kintsugi/policies`. The portal container mounts the repository read-only for this (it previously could not see the repo, so its scans skipped every file check).
- **`kintsugi-audit`** reads `./.kintsugi/policies` from the checkout it runs in (`-policies <dir>` to override). It no longer fetches rules from the portal; it still uploads reports.
- **Template previews** use the same rules.
- **Environments**: removing an environment that rules target is blocked with the rule ids, since the portal can't edit the repo; change those rules in the Studio first. Findings, snapshots and runs can still be reassigned as before.

The four rules seeded in `002_policy_and_fleet_alignment.sql` become the repo's first four files. Migration 013 drops `policy_findings.rule_id`'s foreign key (findings outlive deleted rules) and the `policy_rules` table.

## 3. Drafts and review (Policy Studio)

`policy_rule_changes` holds proposals:

| Column | Meaning |
|---|---|
| `rule_id` | the rule's id (new or existing) |
| `action` | `upsert` or `delete` |
| `definition` | the proposed rule (JSONB; empty for delete) |
| `base_revision` | revision of the repo file it was edited from (`""` = new rule) |
| `status` | `draft` → `in_review` → `approved`, or back to `draft` with a review note; `withdrawn` |
| `created_by`, `reviewed_by`, `review_note`, timestamps | as for templates |

Operators create and submit; admins approve or request changes. An approved change is **landed** by opening it in VSCode: the bridge shows the YAML diff (or the deletion) and writes it into the checkout; the user commits. Each rule's Studio status is derived by comparing the change with the repo:

| Status | When |
|---|---|
| **Active** | in the repo, no open change |
| **Draft / In review** | an open change exists |
| **Approved, not in repo yet** | approved change whose YAML differs from the repo file |
| **Landed** | the repo file now matches the approved change (the change closes itself) |
| **Edited in repo** | the repo file changed since the change was based on it: the change must be rebased before approval |

## 4. Dry run

`POST /api/v1/policies/dry-run` evaluates a definition against current inventory (repo files and watched containers) without recording anything, and returns the findings next to those of the rule's current repo version, so the Studio shows what the change would newly fail or fix.

## 5. API

| Endpoint | Role |
|---|---|
| `GET /api/v1/policies` | viewer: repo rules with Studio status, load problems, open changes |
| `POST /api/v1/policies/dry-run` | viewer |
| `POST /api/v1/policy-changes` · `PUT …/{id}` | operator: create / edit a draft |
| `POST /api/v1/policy-changes/{id}/submit` · `/withdraw` | operator (own) |
| `POST /api/v1/policy-changes/{id}/approve` · `/request-changes` | admin |
| `POST /api/v1/policy-changes/{id}/land` | operator: creates a bridge generation for the approved YAML |

Generations gain a `kind` (`template` or `policy`) so the bridge's fetch/apply protocol is reused; the bridge learns to delete a file when a change retires a rule.

## 6. Deleting and hiding templates and blocks

(The section the roadmap pointed to as `template-builder.md` §12.)

- **Delete** a draft or `in_review` version: its author or an admin. Also a published/deprecated version that **no generation used and no template pins**: admins only.
- **Hide** a published or deprecated version that generations used or templates pin: admins. Hidden versions vanish from the library and pickers but stay readable by id, so history and *Generate again* keep working. **Unhide** restores it.
- Every delete, hide and unhide writes an audit entry.
