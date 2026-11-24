// portal/ui/src/scripts/audits.ts — latest scans, current policy findings,
// fleet alignment and the paginated audit log.
import {
  fetchAuditFindings,
  fetchAuditLog,
  fetchOverview,
  getSelectedEnv,
  matchesEnv,
  onViewChange,
  type AuditEntry,
  type AuditFindingsResponse,
  type AuditRun,
  type FleetSnapshot,
  type InvalidValue,
  type PolicyFinding,
} from '../lib/api';
import { html, joinHtml, setHtml, type SafeHtml } from '../lib/html';
import { alignmentTone, auditActionTone, findingTone, pill } from '../lib/status';
import { buildVscodeFileUri } from '../lib/vscode';

type PolicyFilter = 'all' | 'issues' | 'pass';

let current: AuditFindingsResponse | null = null;
let fleet: FleetSnapshot[] = [];
let policyFilter: PolicyFilter = 'issues';
let logEntries: AuditEntry[] = [];
let logNext: string | null = null;

const byId = (id: string) => document.getElementById(id)!;
const when = (iso: string) => new Date(iso).toLocaleString();

// ---- Latest scans -----------------------------------------------------------

/** Keys with disallowed values (rules with oneOf/pattern). */
const invalid = (f: PolicyFinding): InvalidValue[] => (Array.isArray(f.details?.invalid) ? (f.details.invalid as InvalidValue[]) : []);

function runRepo(r: AuditRun): SafeHtml {
  if (!r.repoRevision) return html`<span class="muted">—</span>`;
  return html`<code>${r.repoBranch ?? ''}@${r.repoRevision}</code>${r.repoDirty ? html` ${pill('uncommitted changes', 'warn')}` : ''}`;
}

function renderRuns(runs: AuditRun[]): void {
  const env = getSelectedEnv();
  const visible = runs.filter((r) => matchesEnv(r, env));
  setHtml(
    byId('runs-tbody'),
    visible.length === 0
      ? html`<tr><td colspan="6" class="muted">No scans yet. Click <strong>↻ Run Audit Scan</strong> or run <code>kintsugi-audit</code>.</td></tr>`
      : visible.map(
          (r) => html`
            <tr>
              <td><code>${r.source}</code><div class="muted meta">${r.actor}</div></td>
              <td>${r.environment}</td>
              <td class="muted">${when(r.createdAt)}</td>
              <td>${runRepo(r)}</td>
              <td>${r.exitCode === 0 ? pill('passed', 'ok') : pill('violations', 'fail')}</td>
              <td class="meta">
                ${r.summary}
                ${r.warnings.length > 0
                  ? html`<details class="run-warnings">
                      <summary>${pill(`${r.warnings.length} warning${r.warnings.length === 1 ? '' : 's'}`, 'warn')}</summary>
                      <ul>${r.warnings.map((w) => html`<li>${w}</li>`)}</ul>
                    </details>`
                  : ''}
              </td>
            </tr>
          `
        )
  );
}

// ---- Findings ---------------------------------------------------------------

/** Repo-relative file a finding refers to, if any (for the VSCode link). */
function findingFile(f: PolicyFinding): string | null {
  const file = f.details?.file;
  if (typeof file === 'string') return file;
  return f.resourceKind === 'gitops_manifest' || f.resourceKind.startsWith('terraform') ? f.resourceName.split('#')[0] : null;
}

function renderFindings(data: AuditFindingsResponse): void {
  const env = getSelectedEnv();
  const rules = new Map(data.rules.map((r) => [r.id, r]));
  const problems = byId('rule-problems');
  problems.hidden = (data.ruleProblems ?? []).length === 0;
  setHtml(problems, html`<strong>Some rule files were skipped:</strong><ul>${(data.ruleProblems ?? []).map((p) => html`<li>${p}</li>`)}</ul>`);

  const inEnv = data.findings.filter((f) => matchesEnv(f, env));
  const counts = { passing: 0, drifted: 0, violations: 0 };
  for (const f of inEnv) {
    if (f.status === 'pass') counts.passing++;
    else if (f.status === 'drift') counts.drifted++;
    else counts.violations++;
  }
  byId('pill-policy-pass').textContent = `${counts.passing} Passing`;
  byId('pill-policy-drift').textContent = `${counts.drifted} Drift`;
  byId('pill-policy-fail').textContent = `${counts.violations} Violations`;

  const shown = inEnv.filter((f) => {
    if (policyFilter === 'issues') return f.status !== 'pass';
    if (policyFilter === 'pass') return f.status === 'pass';
    return true;
  });
  byId('findings-count').textContent = `Showing ${shown.length} of ${inEnv.length}`;

  setHtml(
    byId('policy-findings-tbody'),
    shown.length === 0
      ? html`<tr><td colspan="6" class="muted">${inEnv.length === 0 ? 'No findings yet. Run a scan.' : 'No findings match this filter.'}</td></tr>`
      : shown.map((f) => {
          const rule = rules.get(f.ruleId);
          const file = findingFile(f);
          const reason = typeof f.details?.reason === 'string' ? f.details.reason : '';
          return html`
            <tr>
              <td>
                <code class="break-all">${f.resourceName}</code>
                <div class="muted meta">${f.resourceKind} · ${f.environment} · ${f.source}</div>
              </td>
              <td title="${rule?.description ?? ''}">
                <code>${f.ruleId}</code>
                ${rule ? html`<div class="muted meta">${rule.severity}</div>` : ''}
              </td>
              <td>${pill(f.status, findingTone(f.status))}</td>
              <td>
                ${f.missingKeys.length > 0
                  ? joinHtml(f.missingKeys.map((k) => html`<code>${k}</code>`), ', ')
                  : invalid(f).length === 0
                    ? html`<span class="muted">—</span>`
                    : ''}
                ${invalid(f).map((v) => html`<div><code>${v.key}=${v.value}</code> <span class="muted meta">expected ${v.expected}</span></div>`)}
              </td>
              <td class="muted meta">${reason || '—'}</td>
              <td>${file ? html`<a href="${buildVscodeFileUri(file)}" class="btn-ceramic">Open ↗</a>` : ''}</td>
            </tr>
          `;
        })
  );
}

// ---- Fleet alignment ----------------------------------------------------------

function renderFleet(): void {
  const snapshots = fleet.filter((s) => matchesEnv(s, getSelectedEnv()));
  setHtml(
    byId('fleet-alignment-tbody'),
    snapshots.length === 0
      ? html`<tr><td colspan="6" class="muted">No cluster has reported its alignment yet. Snapshots are uploaded by cluster integrations, not by the repository scan.</td></tr>`
      : snapshots.map(
          (s) => html`
            <tr>
              <td><strong>${s.clusterName}</strong> <span class="muted">(K8s ${s.k8sVersion})</span></td>
              <td>${s.environment}</td>
              <td><code>${s.desiredRevision}</code></td>
              <td><code>${s.observedRevision}</code></td>
              <td>${pill(s.alignmentState, alignmentTone(s))}</td>
              <td class="muted">${when(s.recordedAt)}</td>
            </tr>
          `
        )
  );
}

// ---- Audit log --------------------------------------------------------------

function renderLog(): void {
  setHtml(
    byId('audit-tbody'),
    logEntries.length === 0
      ? html`<tr><td colspan="6" class="muted">No audit log entries for this environment.</td></tr>`
      : logEntries.map((a) => {
          const tail = typeof a.metadata?.output_tail === 'string' ? a.metadata.output_tail : '—';
          return html`
            <tr>
              <td class="muted">${when(a.createdAt)}</td>
              <td>${a.actorEmail}</td>
              <td>${pill(a.action, auditActionTone(a.action))}</td>
              <td><code>${a.target}</code></td>
              <td>${a.environment}</td>
              <td class="muted meta">${tail}</td>
            </tr>
          `;
        })
  );
  byId('audit-load-more').hidden = !logNext;
}

/** Loads the first page (reset) or the next page of the audit log. */
async function loadLog(reset: boolean): Promise<void> {
  const page = await fetchAuditLog(getSelectedEnv(), reset ? null : logNext);
  if (!page) return;
  logEntries = reset ? page.entries : [...logEntries, ...page.entries];
  logNext = page.next;
  renderLog();
}

// ---- Loading ----------------------------------------------------------------

function renderAll(): void {
  if (current) {
    renderRuns(current.runs);
    renderFindings(current);
  }
  renderFleet();
}

async function load(refresh = false): Promise<void> {
  const [findings, overview] = await Promise.all([fetchAuditFindings(), fetchOverview(refresh)]);
  current = findings;
  fleet = overview?.fleetSnapshots ?? [];
  renderAll();
  await loadLog(true);
}

const filterButtons = document.querySelectorAll<HTMLButtonElement>('button[data-policy-filter]');
filterButtons.forEach((btn) => {
  btn.addEventListener('click', () => {
    policyFilter = (btn.dataset.policyFilter as PolicyFilter | undefined) ?? 'all';
    filterButtons.forEach((b) => b.classList.toggle('btn-subtle', b !== btn));
    if (current) renderFindings(current);
  });
});

byId('audit-load-more').addEventListener('click', () => loadLog(false));

byId('run-audit-btn').addEventListener('click', async (e) => {
  const btn = e.currentTarget as HTMLButtonElement;
  const status = byId('run-audit-status');
  const label = btn.textContent;
  btn.disabled = true;
  btn.textContent = 'Scanning...';
  try {
    const res = await fetch('/api/v1/audit/run', { method: 'POST' });
    const body = await res.json().catch(() => ({}));
    status.textContent = res.ok ? body.report?.outputTail ?? 'Scan complete.' : body.error ?? `Scan failed (HTTP ${res.status})`;
    status.hidden = false;
    if (res.ok) await load(true);
  } finally {
    btn.disabled = false;
    btn.textContent = label;
  }
});

onViewChange(() => {
  renderAll();
  loadLog(true); // the environment filter is applied server-side for the log
});
load();
