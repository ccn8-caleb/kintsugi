import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import * as http from 'node:http';
import type { AddressInfo } from 'node:net';
import { test } from 'node:test';
import { fetchGeneration, generationLabel, parseApplyQuery, PortalError, portalBaseUrl, reportApplied } from '../portal';

const ID = '3f2b8c1e-4a5d-4e6f-9a0b-1c2d3e4f5a6b';
const TOKEN = 'ab'.repeat(24);

function file(path: string, content: string) {
  return {
    path,
    content,
    format: 'k8s-yaml',
    sha256: createHash('sha256').update(content).digest('hex'),
    size: Buffer.byteLength(content),
  };
}

const generation = { id: ID, templateSlug: 'web', templateName: 'Web service', templateVersion: 3, createdBy: 'a@b.c' };

/** A fake portal: handler gets each request with its body. */
async function fakePortal(handler: (req: http.IncomingMessage, body: string, res: http.ServerResponse) => void) {
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (c) => (body += c));
    req.on('end', () => handler(req, body, res));
  });
  await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
  const { port } = server.address() as AddressInfo;
  return { url: `http://127.0.0.1:${port}`, close: () => new Promise<void>((r) => server.close(() => r())) };
}

function json(res: http.ServerResponse, status: number, body: unknown) {
  res.writeHead(status, { 'Content-Type': 'application/json' });
  res.end(JSON.stringify(body));
}

test('fetches files with the token and reports back', async () => {
  const files = [file('gitops/apps/shop/deployment.yaml', 'kind: Deployment\n'), file('gitops/apps/shop/service.yaml', 'kind: Service\nmetadata: {name: ü}\n')];
  let reported: unknown;
  const portal = await fakePortal((req, body, res) => {
    if (req.headers.authorization !== `Bearer ${TOKEN}`) return json(res, 401, { error: 'bad token' });
    if (req.method === 'GET' && req.url === `/api/v1/generations/${ID}/files`) return json(res, 200, { generation, files });
    if (req.method === 'POST' && req.url === `/api/v1/generations/${ID}/applied`) {
      reported = JSON.parse(body);
      return json(res, 200, { status: 'recorded' });
    }
    json(res, 404, { error: 'not found' });
  });
  try {
    const base = portalBaseUrl(portal.url);
    const got = await fetchGeneration(base, ID, TOKEN);
    assert.equal(got.generation.templateName, 'Web service');
    assert.deepEqual(got.files.map((f) => f.path), files.map((f) => f.path));
    await reportApplied(base, ID, TOKEN, [files[0].path], [files[1].path]);
    assert.deepEqual(reported, { written: [files[0].path], skipped: [files[1].path] });
  } finally {
    await portal.close();
  }
});

test('refuses tampered or malformed responses', async () => {
  const good = file('a.yaml', 'x: 1\n');
  const cases: Array<[string, unknown, RegExp]> = [
    ['checksum mismatch', { generation, files: [{ ...good, content: 'x: 2\n' }] }, /checksum/],
    ['path traversal', { generation, files: [file('../outside.yaml', 'x')] }, /Refusing/],
    ['absolute path', { generation, files: [file('/etc/cron.d/x', 'x')] }, /Refusing/],
    ['inside .git', { generation, files: [file('.git/hooks/pre-commit', 'x')] }, /Refusing/],
    ['duplicate path', { generation, files: [good, good] }, /twice/],
    ['other generation', { generation: { ...generation, id: '00000000-0000-0000-0000-000000000000' }, files: [good] }, /unexpected/],
    ['no files', { generation }, /unexpected/],
  ];
  for (const [name, body, want] of cases) {
    const portal = await fakePortal((_req, _body, res) => json(res, 200, body));
    try {
      await assert.rejects(fetchGeneration(portalBaseUrl(portal.url), ID, TOKEN), (err: Error) => {
        assert.ok(err instanceof PortalError, name);
        assert.match(err.message, want, name);
        return true;
      });
    } finally {
      await portal.close();
    }
  }
});

test("shows the portal's error message", async () => {
  const portal = await fakePortal((_req, _body, res) => json(res, 401, { error: 'this link is invalid, already used or expired' }));
  try {
    await assert.rejects(fetchGeneration(portalBaseUrl(portal.url), ID, TOKEN), /already used or expired/);
  } finally {
    await portal.close();
  }
});

test('never follows a redirect (the token would go elsewhere)', async () => {
  let elsewhereHits = 0;
  const elsewhere = await fakePortal((_req, _body, res) => {
    elsewhereHits++;
    json(res, 200, {});
  });
  const portal = await fakePortal((_req, _body, res) => {
    res.writeHead(302, { Location: `${elsewhere.url}/steal` });
    res.end();
  });
  try {
    await assert.rejects(fetchGeneration(portalBaseUrl(portal.url), ID, TOKEN), PortalError);
    assert.equal(elsewhereHits, 0);
  } finally {
    await portal.close();
    await elsewhere.close();
  }
});

test('works with a portal under a sub-path', async () => {
  let path = '';
  const portal = await fakePortal((req, _body, res) => {
    path = req.url ?? '';
    json(res, 200, { generation, files: [] });
  });
  try {
    await fetchGeneration(portalBaseUrl(`${portal.url}/kintsugi`), ID, TOKEN);
    assert.equal(path, `/kintsugi/api/v1/generations/${ID}/files`);
  } finally {
    await portal.close();
  }
});

test('an unreachable portal points at the setting', async () => {
  await assert.rejects(fetchGeneration(portalBaseUrl('http://127.0.0.1:1'), ID, TOKEN), /kintsugi\.portalUrl/);
});

test('portalBaseUrl accepts plain http(s) addresses only', () => {
  assert.equal(portalBaseUrl('https://kintsugi.example.net').href, 'https://kintsugi.example.net/');
  assert.equal(portalBaseUrl(' http://localhost:9500/kintsugi ').href, 'http://localhost:9500/kintsugi/');
  for (const bad of ['', 'not a url', 'ftp://x', 'file:///etc', 'http://user:pw@x', 'http://x/?a=1', 'http://x/#y']) {
    assert.throws(() => portalBaseUrl(bad), PortalError, bad);
  }
});

test('parseApplyQuery needs a generation ID and a full token', () => {
  assert.deepEqual(parseApplyQuery(`generation=${ID}&token=${TOKEN}`), { generation: ID, token: TOKEN });
  for (const bad of ['', `generation=${ID}`, `token=${TOKEN}`, `generation=x&token=${TOKEN}`, `generation=${ID}&token=short`]) {
    assert.throws(() => parseApplyQuery(bad), PortalError, bad);
  }
});

test('generationLabel prefers the portal title, else template name and version', () => {
  const base = { id: 'x', templateSlug: 's', templateName: 'Web service', templateVersion: 3, createdBy: 'a' };
  assert.equal(generationLabel(base), 'Web service v3');
  assert.equal(generationLabel({ ...base, kind: 'policy', title: 'Policy change: tf-required-tags' }), 'Policy change: tf-required-tags');
});
