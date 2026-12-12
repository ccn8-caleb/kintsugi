# 008 A project file and labels link everything Kintsugi shows

## Status

Draft (2026-12-12). Option C is recommended. Four questions for the owner are at the end of *Decision*.

## Context

Kintsugi shows repositories, pipelines, containers, clusters, secrets, policy findings and templates, each on its own page. Someone asking "what is the shop made of, and is it healthy?" opens each page and matches names by eye.

The owner wants these linked, by tagging them, so Kintsugi can show a whole project on one page with links to each part of the stack.

Much of what would link them is already there, but isn't used:

| Part | What identifies it today | What it could link to |
|---|---|---|
| Repository | `OWNER/REPO` | The anchor for most other links |
| Pipeline run | `OWNER/REPO`, commit, CI run number | Its repository, pull request and GitHub run. *Repositories* already links to imported runs |
| Container | Compose project, labels, image | Its project, and through the image's standard labels its repository and commit (`org.opencontainers.image.source` and `.revision`) |
| Kubernetes workload | `app.kubernetes.io/part-of`, which the default policy already requires | Its project. Kintsugi sees it in scanned files only, until the cluster integration exists |
| Cluster | Name, environment, the commit it should run | Its environment. The repository isn't recorded, and the page shows sample data |
| Secret | Path, where it's declared, which containers use it | Its project, through those containers or its path |
| Policy finding | Resource name, the scan's commit | The scan doesn't record which repository it read |
| Generated files | Template, values, who generated them | The repository they were written into isn't recorded |

There's no notion of a **project**. A Compose project is the closest, but it covers one host.

## Criteria

- **Little to maintain:** a link that exists in the data is never typed in again.
- **Trustworthy:** a link says why it's there, and a guess never looks like a fact.
- **Same on every part:** one way to say "this belongs to the shop", whatever the part is.
- **Reviewed and kept in Git,** like policy rules, and templates if decision 007 is accepted.
- **Useful with partial data:** one labelled container is already worth showing.

## Options

**A. Tags set in the portal,** kept in its database. Easy to start, and works for parts that can't be labelled. But every new container or repository has to be tagged by hand, the tags go stale when things are renamed, and nothing outside the portal knows them.

**B. Labels only.** Each part carries its project's name: a container label, a Kubernetes label, a Terraform tag. Nothing to keep in step, and the parts describe themselves. But GitHub repositories, secrets and pipelines have no such label to read, and there's nowhere to say what a project is, who owns it or where its documentation lives.

**C. A short file per project, plus labels (recommended).** The file names the project and what can't name itself, mainly its repositories. Labels bring in the rest.

**D. Use an existing catalogue format,** such as Backstage's `catalog-info.yaml`. Useful to a team that already has those files, but it has more concepts than Kintsugi needs and says nothing about containers or secrets. Kintsugi could import it later.

## Decision

**Option C is recommended.** One file per project in `.kintsugi/projects/<slug>.yaml`, beside the policy rules:

```yaml
apiVersion: kintsugi/v1
kind: Project
id: shop
name: Shop
description: The storefront, its API and its workers
owner: storefront-team
repositories:
  - example/shop
  - example/shop-infra
# Only for what a label can't say:
match:
  composeProjects: [shop]
  secretPaths: ["apps/shop/*"]
  clusters: [staging-eu, production-eu]
links:
  - title: Runbook
    url: https://docs.example.com/shop/runbook
```

**How a part finds its project,** first match wins:

1. **Its own label:** `kintsugi.project` on a container, `app.kubernetes.io/part-of` on a Kubernetes object, a `project` tag on a Terraform resource.
2. **The project file:** a listed repository, Compose project, secret path or cluster.
3. **Through another part:** a pipeline run belongs to its repository's project, a container to the repository its image was built from, a secret to the only project that uses it.

Every link shows which of these it came from ("label", "project file", "from its image"). If two projects claim the same part by the same rule, Kintsugi shows both and reports the conflict.

Three things follow from this:

- **Clusters and repositories can belong to several projects.** A container belongs to one.
- **Environments aren't projects.** A part has both, and a project's page is split by environment.
- **An image's labels are set by whoever built the image,** so a link from one is shown as a hint and never grants access to anything.

**What people see**

- **A project chip on every part,** on every page, which opens the project. Each list can be filtered by project.
- **A *Projects* page:** each project with its health, open pull requests, last pipeline and findings.
- **A page per project,** following the path from code to what's running:

  | Section | Shows | Opens |
  |---|---|---|
  | Code | Repositories, open pull requests, unreleased commits | The repository's card |
  | Delivery | Latest runs, what fails and how often | The run and its steps |
  | Running | Containers and workloads by environment, with the commit each was built from, and how far behind the repository it is | The container's details, Grafana |
  | Clusters | Where it runs, and whether each cluster is in line | The cluster |
  | Configuration | Its secrets by name and age, never values | The entry in *Configs & Secrets* |
  | Policy | Open findings on its parts | The finding |

- **An *Unassigned* list:** parts with no project, and the exact line to add for each. *Open in VSCode* writes it when the line belongs in a project file.
- **A map** of the same links as a diagram, later, reusing the container network view's drawing code.

**Nothing is stored twice.** Links are worked out from the current data when a page asks, so there's no table of links to go stale. Viewers see what they can already see on the other pages, and no more.

**Questions for the owner**

1. **Is "project" the right word and size?** It could be a product (the shop), or smaller, a service (the shop's API). Recommended: the product, with `kintsugi.tier` and the part's own name to tell its services apart.
2. **Should the portal also allow tags without Git,** for trying things out? Recommended: no. The *Unassigned* list makes the file quick to write, and two sources would disagree.
3. **Should a policy rule require a project?** Recommended: as an `info` rule at first, so missing ones show in Audits without failing a scan.
4. **Which comes first, this or the new template editor (007)?** Recommended: the template editor, because the one in `development` now shows no template text and blocks 0.7.3. Step 1 below can follow it.

## Consequences

- **Better:**
  - One page answers what a project is made of, whether it's healthy and which commit is running, with a link to each part.
  - Labels that policy rules already ask for become useful, which is a reason to add them.
  - Findings and secrets gain an owner to ask.
- **Worse:**
  - Links are only as good as the labels. Until they're added, pages look sparse.
  - Container images need the two standard labels to link to their code. Most images built by `docker build` alone don't have them.
  - Kintsugi has another file format to document and keep compatible.
- **Next,** each step its own pull request:
  1. Project files, the matching rules, and project chips on repositories, pipelines and containers, whose data is all there. The demo gets two projects.
  2. The *Projects* page, a page per project and the *Unassigned* list.
  3. Secrets, findings and generated files. Scans and generations start recording their repository.
  4. Running commit against repository, from image labels.
  5. Clusters, once their integration replaces the sample data.
  6. The map.
- **Undo:** delete the project files. The chips and pages go, and the parts' own pages work as they do today.

**[guess: confirm before building]**
- Docker reports an image's labels on its containers, so reading them needs no new access.
- The container network view's drawing code can draw other kinds of parts. It was written for networks and containers only.

## Input

On 2026-12-12 the owner asked: "We can work on linking different components stored in Kintsugi together. For example, tagging pipelines, repositories, containers, clusters, etc. to show their relationships. This will eventually allow us to render pages showing the bigger picture of a given project along with links to navigate to specific places in the stack".

