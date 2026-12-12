import { describe, expect, it } from 'vitest';
import { DemoApi, emptyState, normalize, NOT_IN_DEMO, requestKey, RUNS_ON_SERVER, sameRequest, type Computed, type DemoRoute, type DemoState, type Recording, type Role, type Source } from './demo-api';

describe('requestKey', () => {
  // The same cases as internal/demo/key_test.go: both sides must agree.
  const cases: Record<string, string> = {
    '/api/v1/me': '/api/v1/me',
    '/api/v1/me?': '/api/v1/me',
    '/api/v1/pipelines/run?repository=example-shop%2Fapi&key=ci:github:42': '/api/v1/pipelines/run?key=ci%3Agithub%3A42&repository=example-shop%2Fapi',
    '/api/v1/audit/log?limit=50&env=production&before=2026-12-01T10%3A00%3A00Z': '/api/v1/audit/log?before=2026-12-01T10%3A00%3A00Z&env=production&limit=50',
    '/x?b=2&a=1&a=0': '/x?a=0&a=1&b=2',
    "/x?q=a+b~*'()!": "/x?q=a%20b~*'()!",
    '/x?q=%C3%A9%2B': '/x?q=%C3%A9%2B',
  };
  for (const [input, want] of Object.entries(cases)) {
    it(input, () => expect(requestKey(new URL(input, 'https://demo.example.com'))).toBe(want));
  }
});

describe('normalize', () => {
  it('drops empty values at any depth, and ignores key order', () => {
    expect(normalize({ b: '', a: { kinds: [], names: ['x'] }, c: null, d: false })).toEqual({ a: { names: ['x'] }, d: false });
    expect(sameRequest({ definition: { id: 'r', exclude: {}, match: { kinds: ['Job'] } } }, { definition: { match: { kinds: ['Job'] }, id: 'r' } })).toBe(true);
    expect(sameRequest({ values: { app: 'a' } }, { values: { app: 'b' } })).toBe(false);
  });
});

const route = (pattern: string, mode: DemoRoute['mode'], access = 'viewer'): DemoRoute => {
  const [method, path] = pattern.split(' ');
  return { pattern, method, path, mode, access };
};

const ROUTES: DemoRoute[] = [
  route('GET /api/v1/me', 'record', 'session'),
  route('GET /api/v1/dashboard', 'record'),
  route('PUT /api/v1/me/dashboard', 'keep'),
  route('GET /api/v1/audit/log', 'record'),
  route('GET /api/v1/template-blocks', 'record'),
  route('GET /api/v1/template-blocks/{id}', 'record'),
  route('POST /api/v1/template-blocks', 'keep', 'operator'),
  route('PUT /api/v1/template-blocks/{id}', 'keep', 'operator'),
  route('POST /api/v1/template-blocks/{id}/submit', 'keep', 'operator'),
  route('POST /api/v1/template-blocks/{id}/publish', 'keep', 'admin'),
  route('POST /api/v1/template-blocks/{id}/request-changes', 'keep', 'admin'),
  route('POST /api/v1/template-blocks/{id}/new-version', 'keep', 'operator'),
  route('POST /api/v1/template-blocks/{id}/hide', 'keep', 'admin'),
  route('DELETE /api/v1/template-blocks/{id}', 'keep', 'operator'),
  route('POST /api/v1/admin/invites', 'refuse', 'admin'),
  route('POST /api/v1/policies/dry-run', 'computed'),
  route('GET /api/v1/generations', 'absent'),
];

const published = { id: 'b1', slug: 'labels', version: 1, status: 'published', name: 'Labels', createdBy: 'avery@example.com' };
const draft = { id: 'b2', slug: 'probes', version: 1, status: 'draft', name: 'Probes', createdBy: 'jordan@example.com' };

function source(): Source {
  const emails: Record<Role, string> = { viewer: 'sam@example.net', operator: 'jordan@example.com', admin: 'avery@example.com' };
  const files = (role: Role): Record<string, Recording> => ({
    '/api/v1/me': { status: 200, body: { email: emails[role], role } },
    '/api/v1/dashboard': { status: 200, body: { cards: [{ id: 'containers' }], layout: ['containers'], isDefault: true, catalog: [], maxCards: 2 } },
    'demo:dashboard-cards': { status: 200, body: { cards: [{ id: 'containers' }, { id: 'templates' }, { id: 'last_scan' }] } },
    '/api/v1/audit/log?limit=50': { status: 200, body: { entries: [{ id: 'old', action: 'auth.login' }], next: null } },
    '/api/v1/template-blocks': { status: 200, body: { blocks: role === 'viewer' ? [published] : [published, draft] } },
    '/api/v1/template-blocks?hidden=1': { status: 200, body: { blocks: [published, draft] } },
    '/api/v1/template-blocks/b1': { status: 200, body: { ...published, usage: { generations: 0, pinnedBy: 2 } } },
    '/api/v1/template-blocks/b2': { status: 200, body: { ...draft, usage: { generations: 0, pinnedBy: 0 } } },
  });
  const computed: Computed[] = [
    { method: 'POST', path: '/api/v1/policies/dry-run', request: { definition: { id: 'r', match: { kinds: ['Job'] }, exclude: {} } }, status: 200, body: { summary: 'ok' } },
  ];
  return {
    manifest: async () => ({ built: '', version: '0.7.0', roles: ['viewer', 'operator', 'admin'], routes: ROUTES }),
    index: async (role) => Object.fromEntries(Object.keys(files(role)).map((k) => [k, k])),
    file: async (role, name) => files(role)[name],
    computed: async () => computed,
  };
}

function demo(role: Role, state: DemoState = emptyState()) {
  const api = new DemoApi(source(), role, state, () => {}, () => new Date('2026-12-10T12:00:00Z'));
  const call = (method: string, path: string, body?: unknown) => api.handle(method, new URL(path, 'https://demo.example.com'), body);
  return { api, call, state };
}

describe('DemoApi', () => {
  it('answers GETs from the role, and misses with a 404 it remembers', async () => {
    const { api, call } = demo('viewer');
    expect((await call('GET', '/api/v1/me')).body).toEqual({ email: 'sam@example.net', role: 'viewer' });
    expect((await call('GET', '/api/v1/template-blocks')).body).toEqual({ blocks: [published] });
    expect((await call('GET', '/api/v1/template-blocks/b2')).status).toBe(404); // a draft: not for viewers
    expect((await call('GET', '/api/v1/generations')).status).toBe(404);
    expect(api.misses).toEqual(['GET /api/v1/generations']);
  });

  it('refuses what the demo does not do, and what the role may not', async () => {
    expect((await demo('admin').call('POST', '/api/v1/admin/invites', {})).body).toEqual({ error: NOT_IN_DEMO });
    expect((await demo('viewer').call('POST', '/api/v1/template-blocks', { slug: 'x' })).status).toBe(403);
    expect((await demo('operator').call('POST', '/api/v1/template-blocks/b2/publish')).status).toBe(403);
  });

  it('answers a computed request that means the same as a recorded one', async () => {
    const { call } = demo('viewer');
    expect((await call('POST', '/api/v1/policies/dry-run', { definition: { exclude: {}, match: { kinds: ['Job'] }, id: 'r' } })).body).toEqual({ summary: 'ok' });
    expect((await call('POST', '/api/v1/policies/dry-run', { definition: { id: 'r', match: { kinds: ['Pod'] } } })).body).toEqual({ error: RUNS_ON_SERVER, problems: [] });
  });

  it('keeps dashboard cards from the recorded pool', async () => {
    const { call } = demo('admin');
    const saved = await call('PUT', '/api/v1/me/dashboard', { cards: ['templates', 'last_scan'] });
    expect(saved.body).toMatchObject({ layout: ['templates', 'last_scan'], isDefault: false, cards: [{ id: 'templates' }, { id: 'last_scan' }] });
    expect((await call('GET', '/api/v1/dashboard')).body).toMatchObject({ layout: ['templates', 'last_scan'] });
    expect((await call('PUT', '/api/v1/me/dashboard', { cards: ['a', 'b', 'c'] })).status).toBe(400);
  });

  it('keeps the dashboard view without touching the cards', async () => {
    const { call } = demo('admin');
    const before = (await call('GET', '/api/v1/dashboard')).body as { layout: string[] };
    expect((await call('PUT', '/api/v1/me/dashboard', { view: 'grouped' })).body).toMatchObject({ view: 'grouped', layout: before.layout });
    expect((await call('GET', '/api/v1/dashboard')).body).toMatchObject({ view: 'grouped', layout: before.layout });
    expect((await call('PUT', '/api/v1/me/dashboard', { view: 'nope' })).status).toBe(400);
    expect((await call('PUT', '/api/v1/me/dashboard', { reset: true })).body).toMatchObject({ view: 'meters', isDefault: true });
  });

  it('runs a block through review across roles, with audit log entries', async () => {
    const state = emptyState();
    const op = demo('operator', state);
    const created = await op.call('POST', '/api/v1/template-blocks', { slug: 'new', name: 'New' });
    expect(created).toMatchObject({ status: 201, body: { slug: 'new', version: 1, status: 'draft', createdBy: 'jordan@example.com' } });
    const id = (created.body as { id: string }).id;
    expect((await op.call('POST', '/api/v1/template-blocks', { slug: 'new' })).status).toBe(409);
    expect((await op.call('PUT', `/api/v1/template-blocks/${id}`, { slug: 'new', name: 'Renamed' })).body).toMatchObject({ name: 'Renamed' });
    expect((await op.call('POST', `/api/v1/template-blocks/${id}/submit`)).body).toMatchObject({ status: 'in_review' });
    expect((await op.call('PUT', `/api/v1/template-blocks/${id}`, { slug: 'new' })).status).toBe(409);

    const admin = demo('admin', state);
    expect((await admin.call('POST', `/api/v1/template-blocks/${id}/request-changes`, {})).status).toBe(400);
    expect((await admin.call('POST', `/api/v1/template-blocks/${id}/publish`)).body).toMatchObject({ status: 'published', reviewedBy: 'avery@example.com' });

    const viewer = demo('viewer', state);
    const list = (await viewer.call('GET', '/api/v1/template-blocks')).body as { blocks: { slug: string }[] };
    expect(list.blocks.map((b) => b.slug)).toEqual(['labels', 'new']);
    const log = (await viewer.call('GET', '/api/v1/audit/log?limit=50')).body as { entries: { action: string; actorEmail: string }[] };
    expect(log.entries.map((e) => e.action)).toEqual([
      'template.block.publish',
      'template.block.submit',
      'template.block.update',
      'template.block.create',
      'auth.login',
    ]);
    expect(log.entries[0].actorEmail).toBe('avery@example.com');
  });

  it('new versions, hiding and deleting follow the server rules', async () => {
    const state = emptyState();
    const op = demo('operator', state);
    expect((await op.call('POST', '/api/v1/template-blocks/b2/new-version')).status).toBe(409); // a draft
    const v2 = await op.call('POST', '/api/v1/template-blocks/b1/new-version');
    expect(v2.body).toMatchObject({ slug: 'labels', version: 2, status: 'draft' });
    expect((await op.call('POST', '/api/v1/template-blocks/b1/new-version')).status).toBe(409); // one open version at a time
    expect((await op.call('DELETE', '/api/v1/template-blocks/b1')).status).toBe(403);

    const admin = demo('admin', state);
    expect((await admin.call('DELETE', '/api/v1/template-blocks/b1')).status).toBe(409); // pinned by templates
    expect((await admin.call('POST', '/api/v1/template-blocks/b1/hide')).body).toMatchObject({ hiddenAt: '2026-12-10T12:00:00.000Z' });
    const listed = async (url: string) => ((await admin.call('GET', url)).body as { blocks: { id: string }[] }).blocks.map((b) => b.id);
    expect(await listed('/api/v1/template-blocks')).not.toContain('b1');
    expect(await listed('/api/v1/template-blocks?hidden=1')).toContain('b1');

    expect((await op.call('DELETE', '/api/v1/template-blocks/b2')).status).toBe(200); // its author
    expect(await listed('/api/v1/template-blocks?hidden=1')).not.toContain('b2');
    expect((await admin.call('GET', '/api/v1/template-blocks/b2')).status).toBe(404);
  });
});
