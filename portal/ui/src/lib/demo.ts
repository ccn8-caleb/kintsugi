// The public demo's layer in the page (docs/design/delivery-data-and-public-demo.md §5.4).
// Only in a build with PUBLIC_KINTSUGI_DEMO=true: BaseHead.astro installs it
// before any page script runs. It answers /api/v1/* from the recordings in
// /demo-api (DemoApi), shows the demo banner with a role switcher, sends the
// sign-in pages to the Overview, and turns links that leave the demo (VSCode,
// Grafana) into a note on what they do in a full install.
import { DemoApi, emptyState, ROLES, type DemoState, type Manifest, type Role, type Source } from './demo-api';

const ROLE_KEY = 'kintsugi_demo_role';
const STATE_KEY = 'kintsugi_demo_state';
const BASE = '/demo-api';

function read<T>(key: string, fallback: T): T {
  try {
    const raw = sessionStorage.getItem(key);
    return raw ? (JSON.parse(raw) as T) : fallback;
  } catch {
    return fallback;
  }
}

function write(key: string, value: unknown): void {
  try {
    sessionStorage.setItem(key, JSON.stringify(value));
  } catch {
    // Storage full or blocked: the change lasts until the page reloads.
  }
}

export function installDemo(): void {
  const realFetch = window.fetch.bind(window);
  const getJSON = async <T>(path: string): Promise<T> => {
    const res = await realFetch(`${BASE}/${path}`);
    if (!res.ok) throw new Error(`demo data ${path}: HTTP ${res.status}`);
    return (await res.json()) as T;
  };
  let manifest: Promise<Manifest> | null = null;
  const source: Source = {
    manifest: () => (manifest ??= getJSON<Manifest>('manifest.json')),
    index: (role) => getJSON(`${role}/index.json`),
    file: (role, name) => getJSON(`${role}/${name}`),
    computed: () => getJSON('computed.json'),
  };
  const saved = read<string>(ROLE_KEY, 'admin');
  const role: Role = (ROLES as string[]).includes(saved) ? (saved as Role) : 'admin';
  const api = new DemoApi(source, role, read<DemoState>(STATE_KEY, emptyState()), (s) => write(STATE_KEY, s));
  (window as unknown as { __kintsugiDemoMisses: string[] }).__kintsugiDemoMisses = api.misses;

  window.fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const req = input instanceof Request ? input : null;
    const url = new URL(req ? req.url : String(input), window.location.href);
    if (url.origin !== window.location.origin || !url.pathname.startsWith('/api/')) return realFetch(input, init);
    const method = (init?.method ?? req?.method ?? 'GET').toUpperCase();
    let body: unknown;
    const raw = init?.body ?? (req && method !== 'GET' ? await req.clone().text() : undefined);
    if (typeof raw === 'string' && raw) {
      try {
        body = JSON.parse(raw);
      } catch {
        body = raw;
      }
    }
    const res = await api.handle(method, url, body);
    return new Response(JSON.stringify(res.body), { status: res.status, headers: { 'Content-Type': 'application/json' } });
  };

  // Nothing to sign in to: the sign-in and invitation pages go to the Overview.
  if (/^\/(login|invite)(\.html)?$/.test(window.location.pathname)) {
    window.location.replace('/');
    return;
  }

  const ready = (fn: () => void) =>
    document.readyState === 'loading' ? document.addEventListener('DOMContentLoaded', fn, { once: true }) : fn();
  ready(() => {
    document.documentElement.dataset.demo = 'true';
    source.manifest().then((m) => showBanner(m, role), () => showBanner(null, role));
    bindLinksOut();
  });
}

function showBanner(m: Manifest | null, role: Role): void {
  const banner = document.createElement('aside');
  banner.className = 'demo-banner';
  banner.setAttribute('aria-label', 'Demo');
  const text = document.createElement('p');
  // A full commit hash is cut to the usual seven characters.
  const ref = m?.infraNexus?.ref.replace(/^([0-9a-f]{7})[0-9a-f]{33}$/, '$1');
  const scan = ref ? `public scans of infra-nexus ${ref}` : 'public scans of infra-nexus';
  text.append(
    Object.assign(document.createElement('strong'), { textContent: `Demo${m?.version ? ` of Kintsugi ${m.version}` : ''}:` }),
    ` synthetic data and ${scan}. Changes stay in this tab.`,
  );
  const label = document.createElement('label');
  label.textContent = 'View as ';
  const select = document.createElement('select');
  select.id = 'demo-role';
  for (const r of ROLES) select.append(new Option(r, r, false, r === role));
  select.addEventListener('change', () => {
    write(ROLE_KEY, select.value);
    window.location.reload();
  });
  label.append(select);
  const reset = Object.assign(document.createElement('button'), { type: 'button', className: 'btn-ceramic btn-subtle', textContent: 'Undo my changes' });
  reset.addEventListener('click', () => {
    try {
      sessionStorage.removeItem(STATE_KEY);
    } catch {
      // nothing kept
    }
    window.location.reload();
  });
  banner.append(text, label, reset);
  (document.querySelector('.workspace-content') ?? document.body).prepend(banner);
  document.getElementById('logout-btn')?.setAttribute('hidden', '');
}

/** Links that leave the demo show what they'd do instead. */
function bindLinksOut(): void {
  const note = (message: string) => {
    let el = document.getElementById('demo-note');
    if (!el) {
      el = Object.assign(document.createElement('div'), { id: 'demo-note', className: 'demo-note', role: 'status' });
      document.body.append(el);
    }
    el.textContent = message;
    el.hidden = false;
    clearTimeout(Number(el.dataset.timer));
    el.dataset.timer = String(window.setTimeout(() => el && (el.hidden = true), 6000));
  };
  document.addEventListener(
    'click',
    (e) => {
      const target = e.target instanceof Element ? e.target : null;
      const vscode = target?.closest('a[href^="vscode:"], #vscode-terminal-btn');
      const grafana = target?.closest('[data-grafana-container], a[href*="grafana"]');
      // The invented repositories' pull requests and runs.
      const github = target?.closest('a[href^="https://github.example.com/"]');
      if (!vscode && !grafana && !github) return;
      e.preventDefault();
      e.stopPropagation();
      note(
        vscode
          ? 'In a full install this opens the file or runs the command in VSCode, through the Kintsugi bridge extension.'
          : grafana
            ? "In a full install this opens the container's Grafana dashboard."
            : 'In a full install this opens the page on GitHub. The repositories here are invented.',
      );
    },
    true,
  );
}
