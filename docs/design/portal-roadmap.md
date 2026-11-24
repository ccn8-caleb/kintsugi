# Kintsugi Portal Roadmap & Conceptual Architecture

> **Status:** Conceptual planning (post-Template Builder) · **Collected:** 2026-11-23 · **Updated:** 2026-11-24
> **Stack & Conventions:** Go (`github.com/ccn8-caleb/kintsugi/portal`) + embedded Astro UI (`portal/ui/`) on port `8086`, PostgreSQL (`pgx/v5`), VSCode bridge (`ccn8-caleb.kintsugi-bridge`), *Ruri-gawara* ceramic UI (*Night Kiln* / *Daylight Washi*).
> **Related Docs:** [`policy-studio.md` §6](./policy-studio.md#6-deleting-and-hiding-templates-and-blocks) (deleting and hiding templates and blocks) · [`visual-expectations.md`](./visual-expectations.md) (design tokens & component contracts).

---

## Overview & Index

| # | Request | Area | Target Phase |
|---|---|---|---|
| 1 | Deeper Integration with VSCode | Templates & Audits | Phase 5 ✅ |
| 2 | Overview: compact container icons | Containers | Phase 1 ✅ |
| 3 | Platform Containers: list, tile and network views | Containers | Phase 3 ✅ |
| 4 | Shape container views so Kubernetes can reuse them | Containers / Kubernetes | Phase 3 ✅ (model; Kubernetes push later) |
| 5 | Configs & Secrets: replace sample data with real data | Configs & Secrets | Phase 7 ✅ |
| 6 | Toolbar: move host OS choice into Local Path pop-up | Toolbar | Phase 1 ✅ |
| 7 | Environments: filter Platform Containers & manage in-app | Environments | Phase 2 ✅ |
| 8 | Settings page: Users & Access, environments, branding, rules… | Administration | Phase 2 ✅ (rules: Phase 4) |
| 9 | Usable on mobile, with few limitations | Whole app | Phase 6 ✅ |
| 10 | Revisiting Auditing (unified rule builder + VSCode sync) | Audit | Phase 4 ✅ |
| 11 | Visual Gloss & Visual Expectations Spec | UI/UX | Phase 1 ✅ & 6 ✅ |

---

## Recommended Execution Sequence

Separating quick chrome wins and design documentation from schema-dependent tooling avoids rework across the UI and VSCode extension:

1. **Phase 1 — Quick Chrome & Visual Expectations Baseline (Items 6, 2 [Overview], 11a):** Remove the duplicate toolbar OS selector, replace Overview container cards with compact status icons, establish a canonical `docs/visual-expectations.md` design contract for AI-assisted UI work, and fix immediate visual rough edges (brandmark/2FA badge spacing, *Daylight Washi* login wordmark contrast, and light-mode destructive buttons).
2. **Phase 2 — Control Plane & Environments (Items 7 & 8 together):** Introduce `/settings` as the central administration hub and back environments with `portal_settings` so containers, policies, and template previews share a single source of truth.
3. **Phase 3 — Unified Workload Views (Items 3 & 4 together):** Define a source-neutral `Workload` contract first, then build the list, tile, and SVG network views on top of it so Kubernetes plugs in later without rewriting UI components.
4. **Phase 4 — Auditing & Policy Studio (Item 10 + template delete/hide; design: [`policy-studio.md`](./policy-studio.md)):** Unify audit rules (`policy_rules`) with the compositional block/rule paradigm of the Template Builder, adding a visual rule editor and dry-run preview in Settings.
5. **Phase 5 — Deep VSCode Integration (Item 1):** Extend `ccn8-caleb.kintsugi-bridge` with an Activity Bar sidebar and declarative policy/template sync *after* template blocks and audit rule schemas stabilize.
6. **Phase 6 — Mobile Responsiveness & Final Gloss (Items 9 & 11b):** Build all new views mobile-first against `docs/visual-expectations.md`, then run a Playwright phone/tablet pass across existing pages alongside a final visual polish sweep.
7. **Phase 7 — Real Configs & Secrets Metadata (Item 5):** Replace sample data with read-only repository, Docker inspect, and secret-store metadata once the target secret backend is finalized.

---

## Detailed Design & Conceptual Decisions

### 1. Deeper Integration with VSCode

* **Done (2026-11-24):** personal access tokens (Settings → Access tokens) let the extension (0.6.0) act as you. It adds a Kintsugi sidebar (templates, blocks, policy rules with review state), *Insert block* at the cursor (rendered by the portal), policy findings as editor problems on open/save (`POST /api/v1/policies/check`, with line numbers), and proposing rule edits or retirements from the editor as Policy Studio drafts. Not done: completions while typing, and drag-and-drop.
* **Direction:** Embed Kintsugi directly inside VSCode via a **Kintsugi Activity Bar sidebar (TreeView + Webview)** in `tools/vscode-bridge` (`ccn8-caleb.kintsugi-bridge`):
  * **Block & Snippet Insertion:** Browse portal template blocks and audit rules inside VSCode, insert blocks into open YAML/HCL/Dockerfiles, or trigger context-aware snippet completions while typing (avoiding OS-level browser-to-editor drag-and-drop restrictions).
  * **Bidirectional Policy & Template Authoring:** Export/sync audit rules and custom blocks as repo files (e.g., `.kintsugi/policies/*.yaml`) with JSON Schema validation so rules authored in VSCode can be evaluated locally by `kintsugi-audit` and synced back to the portal.

### 2. Overview: Compact Container Icons

* **Done (2026-11-24):** built as described; visual contract in [`visual-expectations.md` §4.4](../visual-expectations.md). The mobile dock's **Logs CLI** button is unchanged.
* **Direction:** Drop the **Logs CLI** buttons and render watched containers in a dense icon grid (state color, health ring, name label/tooltip). Clicking an icon navigates to `/containers?container=<name>` and opens its Details modal; a **View all** link opens `/containers`.
* **Decisions:**
  * **Summary Threshold:** Automatically collapse the icon grid into a compact status summary (`18 running · 1 unhealthy · 2 stopped`) once watched containers exceed **20** (`CONTAINER_ICON_LIMIT`). The collapsed panel still shows icons for containers that are not healthy and running.
  * **Stopped Containers:** **Keep watched stopped containers visible** on the Overview with a muted/hollow ring or warning state, as an unexpectedly exited watched container is a primary operational signal. Unwatched/ephemeral containers remain excluded via `kintsugi.watch=true`.

### 3. Platform Containers: List, Tile, and Network Views

* **Done (2026-11-24):** List, Tiles (grouped, with 10-minute CPU/memory sparklines) and Network views on `/api/v1/workloads`, chosen per user. Unwatched peers and privilege flags (socket mount, socket proxy, host network) as decided below; routes whose container shares no network with Traefik are drawn in red. Privileged mode (`HostConfig.Privileged`) needs a per-container inspect and is not flagged yet.
* **Direction:** Add a per-user view switcher persisted in `user_preferences`:
  * **List:** Existing structured table.
  * **Tile:** Cards grouped by Compose project or `kintsugi.tier` with state, health, and CPU/memory sparklines.
  * **Network:** Interactive topology diagram connecting external entrypoints, Docker networks, and containers; clicking a node opens its Details modal.
* **Decisions:**
  * **Rendering Approach:** Use a **deterministic, layered 3-column SVG diagram** (**External Entrypoints** [published ports & `traefik.http.routers.*`] $\rightarrow$ **Docker Networks** [hubs] $\rightarrow$ **Containers** [nodes]) rather than a physics-based graph library. For 5–40 containers across 2–8 networks, a deterministic layout is readable, zero-dependency, and themeable in both *Night Kiln* and *Daylight Washi*.
  * **Peer Visibility:** Show watched containers as primary nodes and **unwatched containers sharing those networks as dimmed peer nodes** (with a toggle to hide/show unwatched peers) to preserve blast-radius visibility without clutter.
  * **Socket Exposure:** Explicitly flag any container mounting `/var/run/docker.sock` (or connecting to a socket proxy) with a privilege badge/edge in the Network view.

### 4. Preparing for Kubernetes

* **Done (2026-11-24):** `internal/workload` defines the `Workload` model below; Docker maps onto it (`FromDocker`) and the three views read only it. **Still to do:** a Kubernetes mapper fed by pushed snapshots; *Clusters* and the Overview clusters panel still read sample data (`portal/internal/server/demo.go`), and the Overview container icons still read `/api/v1/overview`.
* **Direction:** Build Items 2 and 3 around a source-neutral **`Workload`** model so Kubernetes snapshots feed the same List, Tile, and Network views:

| Workload Field | Docker Source | Kubernetes Source |
|---|---|---|
| `name`, `group` | Container name, Compose project | Pod / Deployment, Namespace |
| `environment` | `kintsugi.env` label (Item 7) $\rightarrow$ Compose mapping $\rightarrow$ default | Cluster $\rightarrow$ environment mapping |
| `state`, `health` | Container state, healthcheck status | Pod phase, readiness / liveness probes |
| `resources` | Docker stats sampler | `metrics-server` or Prometheus |
| `network` | Docker networks, published ports, Traefik labels | Services, Ingress / HTTPRoute, NetworkPolicy |
| `privilegedFlags` | Docker socket mount / privileged mode | HostNetwork / privileged SecurityContext |

* **Decision (Push vs. Pull):** **Standardize on Push** (an in-cluster CronJob/agent or GitOps CI step uploading snapshots to `POST /api/v1/cli/report`), keeping the portal free of remote `kubeconfig` credentials and compatible with NATs/firewalls/Tailscale. Reserve optional read-only ServiceAccount pull strictly for a local cluster if Kintsugi itself is hosted in-cluster.

### 5. Configs & Secrets with Real Data

> Design: [`secrets-inventory.md`](./secrets-inventory.md) (AWS SSM first, OpenBao as the open-source alternative).

* **Done (2026-11-24):** see [`secrets-inventory.md`](./secrets-inventory.md). Repository, Docker runtime and store (AWS SSM or OpenBao) layers, metadata only, with hard-coded / missing-in-store / not-in-runtime / rotation-due / not-declared findings. The fake *Rotate* is replaced by CLI commands. Not done: External Secrets Operator sync status (needs a cluster integration).
* **Direction:** Read-only metadata inspection only (**never store or render plaintext secret values**), rolled out in three incremental layers:
  1. **GitOps Repository Scan:** Parse declared references (`ExternalSecret`, `SealedSecret`, SOPS files, `secretKeyRef`, Compose `env_file` / `${VAR}`, and `.env.example` keys) to establish expected inventory with zero credentials.
  2. **Runtime Inspection:** Read Docker container inspect metadata (mounted secret paths and `env_file` names only).
  3. **Secret Store Metadata:** Query External Secrets Operator sync status (`Synced`, `Error`, last refresh) or cloud store metadata (last rotated / last accessed).
* **Cross-Reference & Page Layout:** Surface drift checks (*declared in Git but missing in runtime*, *present but unused*, *rotation age > N days*). Keep **Configs** and **Secrets Metadata** on the same `/secrets` page as clearly separated panels/tabs so operators can cross-reference config endpoints and secret sync status together during incidents.

### 6. Toolbar: Host OS Inside the Local Path Pop-Up

* **Today:** Toolbar displays both **Local Path** and a separate *Linux / macOS / Windows* selector that duplicates the selector inside `openRepoSettingsModal`.
* **Direction:** Remove the standalone toolbar OS dropdown; keep host OS selection inside the Local Path modal (with live URI preview) and display the active OS on the button label (e.g., `Local Path · Linux`).

### 7. Environments

* **Done (2026-11-24):** stored as `portal_settings` key `environments`; the header filter, Platform Containers, Overview icons and template previews use it. Removing an in-use environment returns 409 with counts and is completed by choosing where the data moves (one transaction). Portal audit scans still record `development`; move them to the host default with Phase 4.
* **Direction:**
  * Store custom environments (`slug`, `display_name`, `colour`, `sort_order`) in `portal_settings`, managed via Settings (Item 8) and consumed by the toolbar, policy rules, and template previews.
  * **Multi-Environment Host Support:** Allow a single Docker host to run multiple environments by resolving container environment via `kintsugi.env` label $\rightarrow$ per-Compose-project mapping in Settings $\rightarrow$ host default environment.
  * **Safe Rename/Delete:** Key references by an immutable `slug` so display names and colors can be edited freely. Block deletion of in-use environments unless the admin reassigns affected rules and findings to another target environment.

### 8. Settings (Application Administration)

* **Done so far (2026-11-24):** `/settings` with tabs *Users & Access* (admins; `/admin` redirects here), *Environments*, *Costs* (moved out of the Customize modal; read-only for non-admins) and *Integrations* (operators and up). *Branding* holds the portal name (header wordmark, tab title, sign-in and invite pages) and a plain-text sign-in message, served with the public `/api/v1/auth/config`. **Later:** logo upload and accent colour (the accent touches the glaze tokens in `visual-expectations.md`, so it needs a design decision first); *Policy Rules* waits for Phase 4.
* **Direction:** Consolidate administration into `/settings` (full access for admins; read-only visibility where appropriate for operators):

| Section | Contents & Source of Truth |
|---|---|
| **Users & Access** | Existing `/admin` user, role, and 2FA management (DB). |
| **Environments** | Dynamic environment definitions and Compose-project mappings (DB `portal_settings`, Item 7). |
| **Branding** | Portal name, logo, accent color, and login message (DB `portal_settings`). |
| **Costs** | Hosting cost configuration moved out of Overview Customize modal (DB `portal_settings`). |
| **Integrations** | Read-only status & diagnostics for env-configured Grafana URL, Docker socket/proxy, and SSO providers (*Docker: connected*, *Grafana: reachable*). |
| **Policy Rules** | Visual editor for audit and tagging rules (Item 10, DB `policy_rules`). |

* **Principle:** Startup parameters and secrets (`DATABASE_URL`, `SESSION_SECRET`, SSO client secrets, listen port) remain strictly in environment variables; runtime-safe configuration lives in PostgreSQL with an audit log entry on every mutation.

### 9. Mobile Usability

* **Done (2026-11-24):** stacked-card tables, full-screen modal sheets, 44px targets, toolbar controls in the drawer, and view-only template/block editors on phones; `e2e/mobile.spec.ts` checks every page at 360/390px in both themes. See `visual-expectations.md` §5.4.
* **Direction:** Build new Phase 2–4 UI mobile-first and run a Playwright viewport audit (phone & tablet breakpoints) across all pages:
  * Collapse tables into stacked cards below `640px`.
  * Render modals as full-screen sheets with `>= 44px` touch targets and fold toolbar controls into the mobile drawer.
  * Keep the template composer and block editor view-only on phones while keeping **Use template**, **Container health triage**, **Audit & drift inspection**, **Template review approvals**, and **User/access administration** fully usable.

### 10. Revisiting Auditing

* **Done (2026-11-24):** see [`policy-studio.md`](./policy-studio.md). Rules are `.kintsugi/policies/*.yaml` in the repository (with a JSON Schema), read identically by portal scans and `kintsugi-audit`; value constraints and a resource matcher; Settings → Policies drafts, reviews (operators draft, admins approve), dry-runs and lands changes through the VSCode bridge. Template and block versions can be deleted or hidden (§6).
* **Direction:** Consolidate **Audit Rules** onto the exact same compositional block/rule model used by the **Template Builder**:
  * Represent rules as structured definitions (scope, resource matcher, required labels/tags/constraints, severity) editable in a visual **Policy Studio** in Settings with a live dry-run preview against current inventory.
  * Support exporting/importing rule definitions as declarative YAML (`.kintsugi/policies/*.yaml`) so rules can also be authored in VSCode with schema validation and run identically via `kintsugi-audit`.

### 11. Visual Gloss & Visual Expectations Spec

* **Today:** Minor layout and contrast rough spots (e.g., brandmark spacing next to the `2FA Enforced` pill, low contrast on the login wordmark in *Daylight Washi* light mode, and light-mode styling on the *Delete* button in Users & Access).
* **Direction:**
  1. **Author `docs/visual-expectations.md` (Design Contract):** Have Claude Code inspect `portal/ui/src/styles/global.css`, `KintsugiLogo.astro`, `ControlTowerLayout.astro`, and existing pages to generate a living visual expectations specification documenting exact CSS tokens, *Night Kiln* / *Daylight Washi* rules, crack-free ceramic surface physics, `<dialog>` modal conventions, and anti-patterns so future implementations stay visually cohesive.
  2. **Targeted Polish Pass:** Fix header badge spacing, ensure WCAG-compliant contrast on light-mode brandmarks and destructive buttons, and tighten alignment across modals and tables without altering the core *Ruri-gawara* design language.

