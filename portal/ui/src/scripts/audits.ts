// portal/ui/src/scripts/audits.ts — fleet alignment, policy findings and the audit log.
import { fetchOverview, getSelectedEnv, matchesEnv, onViewChange, type OverviewResponse } from '../lib/api';
import { html, joinHtml, setHtml } from '../lib/html';
import { alignmentTone, auditActionTone, findingTone, pill } from '../lib/status';
import { buildVscodeFileUri } from '../lib/vscode';

type PolicyFilter = 'all' | 'issues' | 'pass';

let state: OverviewResponse | null = null;
let policyFilter: PolicyFilter = 'all';

/** Finding kinds that refer to a file in the repo, so they get a VSCode link. */
const REPO_FILE_KINDS = new Set(['gitops_manifest', 'terraform_file']);

const byId = (id: string) => document.getElementById(id)!;

async function reload(refresh = false): Promise<void> {
  state = await fetchOverview(refresh);
  render();
}

function render(): void {
  if (!state) return;
  const data = state;
  const env = getSelectedEnv();

  // 1. Fleet alignment
  const snapshots = (data.fleetSnapshots ?? []).filter((s) => matchesEnv(s, env));
  setHtml(
    byId('fleet-alignment-tbody'),
    snapshots.length === 0
      ? html`<tr><td colspan="6" class="muted">No fleet alignment snapshots recorded yet. Click <strong>↻ Run Audit Scan</strong> or run <code>kintsugi-audit</code>.</td></tr>`
      : snapshots.map(
          (s) => html`
            <tr>
              <td><strong>${s.clusterName}</strong> <span class="muted">(K8s ${s.k8sVersion})</span></td>
              <td>${s.environment}</td>
              <td><code>${s.desiredRevision}</code></td>
              <td><code>${s.observedRevision}</code></td>
              <td>${pill(s.alignmentState, alignmentTone(s))}</td>
              <td class="muted">${new Date(s.recordedAt).toLocaleString()}</td>
            </tr>
          `
        )
  );

  // 2. Tagging & label policy findings
  const counts = data.compliance?.counts ?? { passing: 0, drifted: 0, violations: 0 };
  byId('pill-policy-pass').textContent = `${counts.passing} Passing`;
  byId('pill-policy-drift').textContent = `${counts.drifted} Drift`;
  byId('pill-policy-fail').textContent = `${counts.violations} Violations`;

  const findings = (data.compliance?.findings ?? []).filter((f) => {
    if (!matchesEnv(f, env)) return false;
    if (policyFilter === 'issues') return f.status !== 'pass';
    if (policyFilter === 'pass') return f.status === 'pass';
    return true;
  });
  setHtml(
    byId('policy-findings-tbody'),
    findings.length === 0
      ? html`<tr><td colspan="5" class="muted">No policy findings match the current filter.</td></tr>`
      : findings.map(
          (f) => html`
            <tr>
              <td>
                <code>${f.resourceName}</code>
                <div class="muted meta">${f.resourceKind} · ${f.environment}</div>
              </td>
              <td><code>${f.ruleId}</code></td>
              <td>${pill(f.status, findingTone(f.status))}</td>
              <td>
                ${f.missingKeys.length > 0
                  ? joinHtml(f.missingKeys.map((k) => html`<code>${k}</code>`), ', ')
                  : html`<span class="muted">—</span>`}
              </td>
              <td>
                ${REPO_FILE_KINDS.has(f.resourceKind)
                  ? html`<a href="${buildVscodeFileUri(f.resourceName)}" class="btn-ceramic">Open in VSCode ↗</a>`
                  : html`<span class="muted">${f.source}</span>`}
              </td>
            </tr>
          `
        )
  );

  // 3. Audit log
  setHtml(
    byId('audit-tbody'),
    (data.auditLogs ?? [])
      .filter((a) => matchesEnv(a, env, true))
      .map((a) => {
        const tail = typeof a.metadata?.output_tail === 'string' ? a.metadata.output_tail : '—';
        return html`
          <tr>
            <td class="muted">${new Date(a.createdAt).toLocaleString()}</td>
            <td>${a.actorEmail}</td>
            <td>${pill(a.action, auditActionTone(a.action))}</td>
            <td><code>${a.target}</code></td>
            <td>${a.environment}</td>
            <td class="muted meta">${tail}</td>
          </tr>
        `;
      })
  );
}

const filterButtons = document.querySelectorAll<HTMLButtonElement>('button[data-policy-filter]');
filterButtons.forEach((btn) => {
  btn.addEventListener('click', () => {
    policyFilter = (btn.dataset.policyFilter as PolicyFilter | undefined) ?? 'all';
    filterButtons.forEach((b) => b.classList.toggle('btn-subtle', b !== btn));
    render();
  });
});

document.getElementById('run-audit-btn')?.addEventListener('click', async (e) => {
  const btn = e.currentTarget as HTMLButtonElement;
  const label = btn.textContent;
  btn.disabled = true;
  btn.textContent = 'Scanning...';
  try {
    const res = await fetch('/api/v1/audit/run', { method: 'POST' });
    if (res.ok) await reload(true);
  } finally {
    btn.disabled = false;
    btn.textContent = label;
  }
});

onViewChange(render);
reload();
