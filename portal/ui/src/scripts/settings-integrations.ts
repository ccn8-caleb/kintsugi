// Settings → Integrations: read-only status of env-configured connections.
import { html, setHtml, type HtmlValue, type SafeHtml } from '../lib/html';
import { pill, type Tone } from '../lib/status';

interface Integrations {
  docker: { state: string; message: string; host: string; version?: string; os?: string };
  grafana: { configured: boolean; url: string; reachable: boolean; message: string };
  sso: { id: string; name: string; issuer: string; requiredAmr?: string }[];
  cli: { tokenConfigured: boolean };
  secrets: { backend: string; location: string; state: 'off' | 'ok' | 'error'; message?: string; entries: number };
  portal: { publicUrl: string; devMode: boolean; bypass2fa: boolean; auditComposeProjects: string[] | null };
}

const row = (term: string, status: SafeHtml, detail: HtmlValue = '') =>
  html`<dt>${term}</dt><dd>${status} <span class="muted meta">${detail}</span></dd>`;
const state = (ok: boolean, yes: string, no: string, warn = false): SafeHtml =>
  pill(ok ? yes : no, (ok ? 'ok' : warn ? 'warn' : 'fail') as Tone);

async function load(): Promise<void> {
  const list = document.getElementById('integrations-list')!;
  setHtml(list, html`<dt class="muted">Checking…</dt><dd></dd>`);
  const res = await fetch('/api/v1/settings/integrations');
  if (!res.ok) {
    setHtml(list, html`<dt>Error</dt><dd class="form-error">Could not load the status (HTTP ${res.status}).</dd>`);
    return;
  }
  const d = (await res.json()) as Integrations;
  setHtml(list, [
    row(
      'Docker',
      state(d.docker.state === 'connected', 'connected', d.docker.state),
      html`<code>${d.docker.host}</code>${d.docker.version ? ` · Engine ${d.docker.version}` : ''}${d.docker.state === 'connected' ? '' : ` · ${d.docker.message}`}`
    ),
    row(
      'Grafana',
      d.grafana.configured ? state(d.grafana.reachable, 'reachable', 'unreachable') : pill('not set', 'neutral'),
      d.grafana.configured ? html`<code>${d.grafana.url}</code> · ${d.grafana.message}` : 'Set GRAFANA_ROOT_URL for dashboard links.'
    ),
    row(
      'Single sign-on',
      d.sso.length ? pill(`${d.sso.length} provider${d.sso.length === 1 ? '' : 's'}`, 'ok') : pill('off', 'neutral'),
      d.sso.length
        ? d.sso.map((p) => html`<br /><strong>${p.name}</strong> <code>${p.issuer}</code>${p.requiredAmr ? ` · requires ${p.requiredAmr}` : ''}`)
        : 'Local accounts only. Configure OIDC providers to enable SSO.'
    ),
    row(
      'Secret store',
      d.secrets.state === 'off'
        ? pill('off', 'neutral')
        : state(d.secrets.state === 'ok', d.secrets.backend === 'aws-ssm' ? 'AWS SSM' : 'OpenBao', 'unreachable'),
      d.secrets.state === 'off'
        ? 'Set SECRETS_BACKEND (aws-ssm or openbao) for Configs & Secrets store metadata.'
        : d.secrets.state === 'ok'
          ? html`<code>${d.secrets.location}</code> · ${d.secrets.entries} entries (metadata only)`
          : d.secrets.message ?? ''
    ),
    row('Audit CLI uploads', state(d.cli.tokenConfigured, 'token set', 'no token', true), 'kintsugi-audit authenticates with CLI_TOKEN.'),
    row('Public URL', html`<code>${d.portal.publicUrl}</code>`, 'Used for invitation links and SSO redirects.'),
    row(
      'Mode',
      d.portal.devMode ? pill(d.portal.bypass2fa ? 'dev · 2FA bypass' : 'dev', 'warn') : pill('production', 'ok'),
      d.portal.devMode ? 'Dev mode listens on localhost only.' : ''
    ),
    row(
      'Audited Compose projects',
      html`<span>${d.portal.auditComposeProjects?.length ? d.portal.auditComposeProjects.join(', ') : 'none'}</span>`,
      'AUDIT_COMPOSE_PROJECTS: checked by the docker_label rule even without kintsugi.* labels.'
    ),
  ]);
}

export function initIntegrationsTab(): void {
  document.getElementById('integrations-refresh')!.addEventListener('click', load);
  load();
}
