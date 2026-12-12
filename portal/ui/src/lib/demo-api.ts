// The public demo's API, answered in the browser from recorded responses
// (docs/design/delivery-data-and-public-demo.md §5.4). No DOM here: demo.ts
// installs it in the page, and demo-api.test.ts drives it directly.
//
// - GET: the visitor's role's recording, with the writes kept in this tab
//   applied on top (dashboard cards, container view, template and block
//   versions, and their audit log entries).
// - Writes the demo keeps: checked against the role, as the server does,
//   then kept in the state (sessionStorage in the page).
// - Writes the demo refuses: 403 "Not available in the demo".
// - Computed (template preview, policy dry-run): answered from a recording
//   when the request matches one, otherwise "runs on the server".

import { DEFAULT_VIEW, isDashboardView } from './summary-cards';

export type Role = 'viewer' | 'operator' | 'admin';
export const ROLES: Role[] = ['viewer', 'operator', 'admin'];

export interface DemoRoute {
  pattern: string;
  method: string;
  path: string;
  mode: 'record' | 'keep' | 'computed' | 'refuse' | 'absent';
  access: string;
}

export interface Manifest {
  built: string;
  version: string;
  infraNexus?: { ref: string; commit: string };
  roles: Role[];
  routes: DemoRoute[];
}

export interface Recording {
  status: number;
  body: unknown;
}

export interface Computed extends Recording {
  method: string;
  path: string;
  request: unknown;
}

/** Where the recordings come from: demo.ts reads them over HTTP, tests from memory. */
export interface Source {
  manifest(): Promise<Manifest>;
  /** A role's index: request key → file name. */
  index(role: Role): Promise<Record<string, string>>;
  file(role: Role, name: string): Promise<Recording>;
  computed(): Promise<Computed[]>;
}

type Item = Record<string, unknown> & { id: string; slug: string; version: number; status: string };
type Kind = 'block' | 'template';

/** What the visitor changed in this tab. Shared by every role, so an operator's draft can be published as admin. */
export interface DemoState {
  dashboards: Partial<Record<Role, string[] | null>>;
  views: Partial<Record<Role, string>>;
  /** How the summary is drawn; optional, as tabs opened before it existed lack it. */
  dashboardViews?: Partial<Record<Role, string>>;
  /** Template and block versions created or changed, by id. */
  items: Record<string, Item & { kind: Kind }>;
  deleted: string[];
  audit: AuditEntry[];
  seq: number;
}

interface AuditEntry {
  id: string;
  actorEmail: string;
  action: string;
  target: string;
  environment: string;
  metadata?: Record<string, unknown>;
  createdAt: string;
}

export const emptyState = (): DemoState => ({ dashboards: {}, views: {}, items: {}, deleted: [], audit: [], seq: 0 });

/** The message for writes the demo doesn't make. */
export const NOT_IN_DEMO = 'Not available in the demo: it has no server. A full install makes this change.';
/** The message for computed requests with input the demo has no recording for. */
export const RUNS_ON_SERVER = 'This runs on the server in a full install. The demo only has results for the values it shows first.';

const DEFAULT_CARDS = ['containers', 'policy_violations', 'last_scan', 'monthly_cost'];
const RANK: Record<string, number> = { viewer: 1, operator: 2, admin: 3 };

/**
 * The canonical form of a request URL, as the recorder's demo.Key writes it:
 * the path, then the query parameters sorted by name and value, each encoded
 * with encodeURIComponent.
 */
export function requestKey(url: URL): string {
  const pairs = [...url.searchParams.entries()].sort(([ak, av], [bk, bv]) => (ak < bk ? -1 : ak > bk ? 1 : av < bv ? -1 : av > bv ? 1 : 0));
  const query = pairs.map(([k, v]) => `${encodeURIComponent(k)}=${encodeURIComponent(v)}`).join('&');
  return safeDecode(url.pathname) + (query ? `?${query}` : '');
}

function safeDecode(path: string): string {
  try {
    return decodeURIComponent(path);
  } catch {
    return path;
  }
}

/**
 * A request body reduced to what it means: empty strings, lists, objects and
 * nulls dropped, at any depth. A form leaves out an empty field where the API
 * sends it empty, so two requests that mean the same compare equal.
 */
export function normalize(v: unknown): unknown {
  if (Array.isArray(v)) {
    const out = v.map(normalize).filter((x) => x !== undefined);
    return out.length ? out : undefined;
  }
  if (v && typeof v === 'object') {
    const out: Record<string, unknown> = {};
    for (const k of Object.keys(v as object).sort()) {
      const x = normalize((v as Record<string, unknown>)[k]);
      if (x !== undefined) out[k] = x;
    }
    return Object.keys(out).length ? out : undefined;
  }
  if (v === '' || v === null || v === undefined) return undefined;
  return v;
}

export const sameRequest = (a: unknown, b: unknown) => JSON.stringify(normalize(a)) === JSON.stringify(normalize(b));

function routeRegex(path: string): RegExp {
  const parts = path.split(/\{[^}]+\}/).map((p) => p.replace(/[.*+?^$()|[\]\\]/g, '\\$&'));
  return new RegExp(`^${parts.join('([^/]+)')}$`);
}

export interface DemoResponse {
  status: number;
  body: unknown;
}

const reply = (status: number, body: unknown): DemoResponse => ({ status, body });
const error = (status: number, message: string): DemoResponse => reply(status, { error: message });

export class DemoApi {
  private routes: { route: DemoRoute; re: RegExp }[] | null = null;
  private indexes = new Map<Role, Promise<Record<string, string>>>();
  private files = new Map<string, Promise<Recording>>();
  private computedP: Promise<Computed[]> | null = null;
  /** Requests the demo had no recording for, for the smoke test (window.__kintsugiDemoMisses). */
  readonly misses: string[] = [];

  constructor(
    private source: Source,
    public role: Role,
    private state: DemoState,
    private save: (s: DemoState) => void,
    private now: () => Date = () => new Date(),
  ) {}

  async manifest(): Promise<Manifest> {
    return this.source.manifest();
  }

  private async route(method: string, path: string): Promise<{ route: DemoRoute; params: string[] } | null> {
    if (!this.routes) {
      const m = await this.source.manifest();
      this.routes = m.routes.map((route) => ({ route, re: routeRegex(route.path) }));
    }
    for (const { route, re } of this.routes) {
      if (route.method !== method) continue;
      const hit = re.exec(path);
      if (hit) return { route, params: hit.slice(1).map(safeDecode) };
    }
    return null;
  }

  /** The recording for key as role, or null. */
  private async recorded(role: Role, key: string): Promise<Recording | null> {
    let idx = this.indexes.get(role);
    if (!idx) {
      idx = this.source.index(role);
      this.indexes.set(role, idx);
    }
    const name = (await idx)[key];
    if (!name) return null;
    const fileKey = `${role}/${name}`;
    let f = this.files.get(fileKey);
    if (!f) {
      f = this.source.file(role, name);
      this.files.set(fileKey, f);
    }
    // A copy: answers are changed before they're returned.
    return structuredClone(await f);
  }

  private async me(): Promise<{ email: string }> {
    const r = await this.recorded(this.role, '/api/v1/me');
    return (r?.body as { email: string }) ?? { email: `${this.role}@example.com` };
  }

  /** Answers one API request. body is the parsed JSON request body, if any. */
  async handle(method: string, url: URL, body?: unknown): Promise<DemoResponse> {
    const path = safeDecode(url.pathname);
    const found = await this.route(method, path);
    if (!found) return this.miss(method, url, 'no such route');
    const { route, params } = found;
    switch (route.mode) {
      case 'record':
        return this.get(url);
      case 'refuse':
        return error(403, NOT_IN_DEMO);
      case 'computed':
        return this.computed(path, body);
      case 'keep':
        if (route.access in RANK && RANK[this.role] < RANK[route.access]) return error(403, 'your role does not allow this action');
        return this.keep(route, params, body);
      default:
        return this.miss(method, url, 'not part of the demo');
    }
  }

  private miss(method: string, url: URL, why: string): DemoResponse {
    const what = `${method} ${requestKey(url)}`;
    this.misses.push(what);
    console.warn(`Kintsugi demo: no answer for ${what} (${why})`);
    return error(404, 'Not in the demo recording');
  }

  // ---- GET ---------------------------------------------------------------------------

  private async get(url: URL): Promise<DemoResponse> {
    const key = requestKey(url);
    const path = safeDecode(url.pathname);
    const catalog = /^\/api\/v1\/(template-blocks|templates)(?:\/([^/]+))?$/.exec(path);
    if (catalog) return this.getCatalog(catalog[1] === 'templates' ? 'template' : 'block', catalog[2], url);
    const rec = await this.recorded(this.role, key);
    if (!rec) return this.miss('GET', url, 'not recorded');
    if (rec.status !== 200) return rec;
    if (path === '/api/v1/dashboard') return this.dashboard(rec);
    if (path === '/api/v1/workloads' && this.state.views[this.role]) {
      (rec.body as Record<string, unknown>).view = this.state.views[this.role];
    }
    if (path === '/api/v1/audit/log' && !url.searchParams.get('before')) {
      const page = rec.body as { entries: AuditEntry[] };
      page.entries = [...this.state.audit].reverse().concat(page.entries);
    }
    return rec;
  }

  private async dashboard(rec: Recording): Promise<DemoResponse> {
    const layout = this.state.dashboards[this.role];
    const d = rec.body as Record<string, unknown>;
    const view = this.state.dashboardViews?.[this.role];
    if (view !== undefined) d.view = view || DEFAULT_VIEW;
    if (layout === undefined) return rec;
    const pool = await this.recorded(this.role, 'demo:dashboard-cards');
    const cards = (pool?.body as { cards: { id: string }[] } | undefined)?.cards ?? [];
    const ids = layout ?? DEFAULT_CARDS;
    d.layout = ids;
    d.isDefault = layout === null;
    d.cards = ids.map((id) => cards.find((c) => c.id === id)).filter(Boolean);
    return reply(200, d);
  }

  // ---- Template and block versions ------------------------------------------------------

  private static base(kind: Kind) {
    return kind === 'block' ? '/api/v1/template-blocks' : '/api/v1/templates';
  }

  /** Every version an admin sees (hidden ones too), with this tab's changes applied. */
  private async allItems(kind: Kind): Promise<Item[]> {
    const rec = await this.recorded('admin', `${DemoApi.base(kind)}?hidden=1`);
    const field = kind === 'block' ? 'blocks' : 'templates';
    const list = ((rec?.body as Record<string, Item[]> | undefined)?.[field] ?? []).filter((i) => !this.state.deleted.includes(i.id));
    const out = list.map((i) => this.state.items[i.id] ?? i);
    for (const i of Object.values(this.state.items)) {
      if (i.kind === kind && !list.some((x) => x.id === i.id) && !this.state.deleted.includes(i.id)) out.push(i);
    }
    return out.map((i) => {
      const { kind: _kind, ...rest } = i as Item & { kind?: Kind };
      return rest as Item;
    });
  }

  private visible(item: Item): boolean {
    return RANK[this.role] >= RANK.operator || item.status === 'published' || item.status === 'deprecated';
  }

  private async item(kind: Kind, id: string): Promise<Item | null> {
    if (this.state.deleted.includes(id)) return null;
    const kept = this.state.items[id];
    if (kept) {
      if (kept.kind !== kind) return null;
      const { kind: _kind, ...rest } = kept;
      return rest as Item;
    }
    const rec = await this.recorded('admin', `${DemoApi.base(kind)}/${id}`);
    return rec && rec.status === 200 ? (rec.body as Item) : null;
  }

  private async getCatalog(kind: Kind, id: string | undefined, url: URL): Promise<DemoResponse> {
    if (id === undefined) {
      const withHidden = url.searchParams.get('hidden') === '1' && this.role === 'admin';
      const items = (await this.allItems(kind)).filter((i) => this.visible(i) && (withHidden || !i.hiddenAt));
      for (const i of items) delete i.usage;
      return reply(200, { [kind === 'block' ? 'blocks' : 'templates']: items });
    }
    const item = await this.item(kind, id);
    if (!item || !this.visible(item)) return error(404, `${kind} not found`);
    return reply(200, { usage: { generations: 0, pinnedBy: 0 }, ...item });
  }

  private keepItem(kind: Kind, item: Item): void {
    this.state.items[item.id] = { ...item, kind };
  }

  private async audit(action: string, target: string, metadata: Record<string, unknown>): Promise<void> {
    const me = await this.me();
    this.state.seq++;
    this.state.audit.push({
      id: `demo-${this.state.seq}`,
      actorEmail: me.email,
      action,
      target,
      environment: 'all',
      metadata,
      createdAt: this.now().toISOString(),
    });
  }

  private newId(): string {
    this.state.seq++;
    const n = this.state.seq.toString(16).padStart(12, '0');
    return `00000000-0000-4000-8000-${n}`;
  }

  private async keep(route: DemoRoute, params: string[], body: unknown): Promise<DemoResponse> {
    const res = await this.keepInner(route, params, (body ?? {}) as Record<string, unknown>);
    if (res.status < 300) this.save(this.state);
    return res;
  }

  private async keepInner(route: DemoRoute, params: string[], body: Record<string, unknown>): Promise<DemoResponse> {
    if (route.path === '/api/v1/me/dashboard') {
      const view = String(body.view ?? '');
      if (view && !isDashboardView(view)) return error(400, `unknown view "${view}"`);
      const cards = body.reset || !body.cards ? null : [...new Set(body.cards as string[])];
      const rec = await this.recorded(this.role, '/api/v1/dashboard');
      const max = (rec?.body as { maxCards?: number } | undefined)?.maxCards ?? 8;
      if (cards && cards.length > max) return error(400, `choose at most ${max} cards`);
      if (body.reset || cards) this.state.dashboards[this.role] = cards;
      if (body.reset || view) this.state.dashboardViews = { ...this.state.dashboardViews, [this.role]: view };
      return rec ? this.dashboard(rec) : error(404, 'Not in the demo recording');
    }
    if (route.path === '/api/v1/me/container-view') {
      const view = String(body.view ?? '');
      if (!['list', 'tile', 'network'].includes(view)) return error(400, 'view must be list, tile or network');
      this.state.views[this.role] = view;
      return reply(200, { view });
    }
    const m = /^\/api\/v1\/(template-blocks|templates)(?:\/\{id\}(?:\/([a-z-]+))?)?$/.exec(route.path);
    if (!m) return error(403, NOT_IN_DEMO);
    const kind: Kind = m[1] === 'templates' ? 'template' : 'block';
    const action = route.method === 'DELETE' ? 'delete' : m[2] ?? (route.method === 'POST' ? 'create' : 'update');
    return this.catalogWrite(kind, action, params[0], body);
  }

  private async catalogWrite(kind: Kind, action: string, id: string | undefined, body: Record<string, unknown>): Promise<DemoResponse> {
    const prefix = kind === 'block' ? 'template.block.' : 'template.';
    const me = await this.me();
    const now = this.now().toISOString();
    const all = await this.allItems(kind);

    if (action === 'create') {
      const slug = String(body.slug ?? '');
      if (!slug) return error(400, 'slug is required');
      if (all.some((i) => i.slug === slug)) return error(409, `slug ${slug} is taken`);
      const item: Item = { ...body, id: this.newId(), slug, version: 1, status: 'draft', createdBy: me.email, createdAt: now, updatedAt: now };
      this.keepItem(kind, item);
      await this.audit(prefix + 'create', slug, { version: 1 });
      return reply(201, item);
    }

    const item = id === undefined ? null : await this.item(kind, id);
    if (!item) return error(404, `${kind} not found`);
    const wrongStatus = () => error(409, `this action is not allowed in the ${kind}'s current status`);

    switch (action) {
      case 'update': {
        if (item.status !== 'draft') return wrongStatus();
        if (body.slug !== undefined && body.slug !== item.slug) return error(400, `a ${kind}'s slug can't be changed`);
        const updated = { ...item, ...body, slug: item.slug, updatedAt: now };
        this.keepItem(kind, updated);
        await this.audit(prefix + 'update', item.slug, { version: item.version });
        return reply(200, updated);
      }
      case 'new-version': {
        if (item.status !== 'published' && item.status !== 'deprecated') return wrongStatus();
        const versions = all.filter((i) => i.slug === item.slug);
        if (versions.some((i) => i.status === 'draft' || i.status === 'in_review')) {
          return error(409, `${item.slug} already has a version in draft or review`);
        }
        const { reviewNote: _n, reviewedBy: _r, publishedAt: _p, hiddenAt: _h, usage: _u, ...rest } = item;
        const version = Math.max(...versions.map((i) => i.version)) + 1;
        const created: Item = { ...rest, id: this.newId(), version, status: 'draft', createdBy: me.email, createdAt: now, updatedAt: now };
        this.keepItem(kind, created);
        await this.audit(prefix + 'new_version', item.slug, { version });
        return reply(201, created);
      }
      case 'submit':
      case 'publish':
      case 'request-changes':
      case 'deprecate': {
        const rules: Record<string, [string[], string]> = {
          submit: [['draft'], 'in_review'],
          publish: [['in_review'], 'published'],
          'request-changes': [['in_review'], 'draft'],
          deprecate: [['published'], 'deprecated'],
        };
        const [from, to] = rules[action];
        const note = String(body.note ?? '').trim();
        if (action === 'request-changes' && !note) return error(400, 'say what needs to change (note)');
        if (!from.includes(item.status)) return wrongStatus();
        const next: Item = { ...item, status: to, updatedAt: now };
        if (to === 'draft') next.reviewNote = note || undefined;
        if (from.includes('in_review') && (to === 'published' || to === 'draft')) next.reviewedBy = me.email;
        if (to === 'published') next.publishedAt = now;
        this.keepItem(kind, next);
        await this.audit(prefix + action.replace('-', '_'), item.slug, { version: item.version, note });
        return reply(200, next);
      }
      case 'delete': {
        if (item.status === 'draft' || item.status === 'in_review') {
          if (this.role !== 'admin' && item.createdBy !== me.email) return error(403, 'only its author or an admin can delete this version');
        } else if (this.role !== 'admin') {
          return error(403, 'only admins can delete published versions');
        }
        const usage = item.usage as { generations?: number; pinnedBy?: number } | undefined;
        if (usage && ((usage.generations ?? 0) > 0 || (usage.pinnedBy ?? 0) > 0)) {
          return error(409, "can't delete: something still refers to it. Hide it instead to remove it from the library.");
        }
        delete this.state.items[item.id];
        this.state.deleted.push(item.id);
        await this.audit(prefix + 'delete', item.slug, { version: item.version, status: item.status });
        return reply(200, { deleted: item.id });
      }
      case 'hide':
      case 'unhide': {
        if (item.status !== 'published' && item.status !== 'deprecated') {
          return error(409, 'only published or deprecated versions can be hidden; delete drafts instead');
        }
        const next: Item = { ...item, updatedAt: now };
        if (action === 'hide') next.hiddenAt = now;
        else delete next.hiddenAt;
        this.keepItem(kind, next);
        await this.audit(prefix + action, item.slug, { version: item.version });
        return reply(200, next);
      }
    }
    return error(403, NOT_IN_DEMO);
  }

  // ---- Computed ------------------------------------------------------------------------

  private async computed(path: string, body: unknown): Promise<DemoResponse> {
    if (!this.computedP) this.computedP = this.source.computed();
    const hit = (await this.computedP).find((c) => c.path === path && sameRequest(c.request, body));
    if (hit) return reply(hit.status, structuredClone(hit.body));
    return reply(501, { error: RUNS_ON_SERVER, problems: [] });
  }
}
