import assert from 'node:assert/strict';
import * as http from 'node:http';
import type { AddressInfo } from 'node:net';
import { test } from 'node:test';
import { PortalClient } from '../client';
import { PortalError } from '../portal';

const TOKEN = `kpat_${'ab'.repeat(24)}`;

async function serve(handler: (req: http.IncomingMessage, body: string, res: http.ServerResponse) => void) {
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (c) => (body += c));
    req.on('end', () => handler(req, body, res));
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  const { port } = server.address() as AddressInfo;
  return { url: new URL(`http://127.0.0.1:${port}/`), close: () => new Promise<void>((r) => server.close(() => r())) };
}

const reply = (res: http.ServerResponse, status: number, body: unknown) => {
  res.writeHead(status, { 'Content-Type': 'application/json' });
  res.end(JSON.stringify(body));
};

test('rejects strings that are not access tokens', () => {
  assert.throws(() => new PortalClient(new URL('http://x/'), 'kintsugi-local-cli-token'), PortalError);
  assert.throws(() => new PortalClient(new URL('http://x/'), `kpat_${'g'.repeat(48)}`), PortalError);
});

test('sends the token as a bearer header and posts JSON', async () => {
  const seen: { auth?: string; method?: string; body?: string; path?: string }[] = [];
  const srv = await serve((req, body, res) => {
    seen.push({ auth: req.headers.authorization, method: req.method, body, path: req.url });
    reply(res, 200, { ok: true });
  });
  try {
    const c = new PortalClient(srv.url, TOKEN);
    assert.deepEqual(await c.get('/api/v1/me'), { ok: true });
    await c.post('/api/v1/policy-changes', { action: 'delete', ruleId: 'x' });
    assert.equal(seen[0].auth, `Bearer ${TOKEN}`);
    assert.equal(seen[0].path, '/api/v1/me');
    assert.equal(seen[1].method, 'POST');
    assert.deepEqual(JSON.parse(seen[1].body!), { action: 'delete', ruleId: 'x' });
    assert.equal(c.page('/settings#policies'), `${srv.url.origin}/settings#policies`);
  } finally {
    await srv.close();
  }
});

test('explains a dead token and surfaces the portal error with its problems', async () => {
  const srv = await serve((req, _body, res) => {
    if (req.url === '/api/v1/me') return reply(res, 401, { error: 'this access token is invalid, expired or revoked' });
    reply(res, 400, { error: 'the rule is not valid', problems: ['scope "nope"', 'require needs at least one key'] });
  });
  try {
    const c = new PortalClient(srv.url, TOKEN);
    await assert.rejects(c.get('/api/v1/me'), /Kintsugi: Sign in/);
    await assert.rejects(c.post('/api/v1/policy-changes', {}), /the rule is not valid \(scope "nope"; require needs at least one key\)/);
  } finally {
    await srv.close();
  }
});

test('never follows a redirect (the token would go with it)', async () => {
  const srv = await serve((_req, _body, res) => {
    res.writeHead(302, { Location: 'http://example.invalid/steal' });
    res.end();
  });
  try {
    await assert.rejects(new PortalClient(srv.url, TOKEN).get('/api/v1/me'), /Can't reach the Kintsugi portal/);
  } finally {
    await srv.close();
  }
});

test('names invalid parameters', async () => {
  const srv = await serve((_req, _body, res) => reply(res, 422, { error: 'some parameters are not valid', parameters: { team: 'must match ^[a-z]' } }));
  try {
    await assert.rejects(new PortalClient(srv.url, TOKEN).post('/x', {}), /some parameters are not valid \(team must match \^\[a-z\]\)/);
  } finally {
    await srv.close();
  }
});
