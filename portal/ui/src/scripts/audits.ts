// portal/ui/src/scripts/audits.ts
import {
  bindSharedShellEvents,
  fetchOverview,
  getSelectedEnv,
  type OverviewResponse,
} from '../lib/api';
import { html, joinHtml, setHtml } from '../lib/html';
import { buildVscodeFileUri } from '../lib/vscode';

let state: OverviewResponse | null = null;
let policyFilter: 'all' | 'issues' | 'pass' = 'all';

async function reload(): Promise<void> {
  state = await fetchOverview();
  render();
}

function render(): void {
  if (!state) return;
  const current = state;
  const envFilter = getSelectedEnv();

  // 1. Fleet Alignment
  const fleetTbody = document.getElementById('fleet-alignment-tbody')!;
  const snapshots = (current.fleetSnapshots ?? []).filter(
    (s) => envFilter === 'all' || s.environment === envFilter
  );

  setHtml(
    fleetTbody,
    snapshots.length === 0
      ? html`<tr><td colspan="6" class="muted">No fleet alignment snapshots recorded yet. Click <strong>↻ Run Audit Scan</strong> or run <code>kintsugi-audit</code>.</td></tr>`
      : snapshots.map((s) => {
          const isAligned = s.alignmentState === 'aligned' && s.desiredRevision === s.observedRevision;
          const pillClass = isAligned ? 'pill-ok' : s.alignmentState === 'sleeping' ? 'pill-sleep' : 'pill-fail';
          return html`
            <tr>
              <td><strong>${s.clusterName}</strong> <span class="muted">(K8s ${s.k8sVersion})</span></td>
              <td>${s.environment}</td>
              <td><code>${s.desiredRevision}</code></td>
              <td><code>${s.observedRevision}</code></td>
              <td><span class="pill ${pillClass}">${s.alignmentState}</span></td>
              <td class="muted">${new Date(s.recordedAt).toLocaleString()}</td>
            </tr>
          `;
        })
  );

  // 2. Tagging & Label Policy Findings
  const counts = current.compliance?.counts ?? { passing: 0, drifted: 0, violations: 0 };
  document.getElementById('pill-policy-pass')!.textContent = `${counts.passing} Passing`;
  document.getElementById('pill-policy-drift')!.textContent = `${counts.drifted} Drift`;
  document.getElementById('pill-policy-fail')!.textContent = `${counts.violations} Violations`;

  const findingsTbody = document.getElementById('policy-findings-tbody')!;
  const filteredFindings = (current.compliance?.findings ?? []).filter((f) => {
    if (envFilter !== 'all' && f.environment !== envFilter) return false;
    if (policyFilter === 'issues') return f.status !== 'pass';
    if (policyFilter === 'pass') return f.status === 'pass';
    return true;
  });

  setHtml(
    findingsTbody,
    filteredFindings.length === 0
      ? html`<tr><td colspan="5" class="muted">No policy findings match the current filter.</td></tr>`
      : filteredFindings.map((f) => {
          const pillClass =
            f.status === 'pass' ? 'pill-ok' : f.status === 'drift' ? 'pill-sleep' : 'pill-fail';
          const missingText =
            f.missingKeys && f.missingKeys.length > 0
              ? joinHtml(f.missingKeys.map((k) => html`<code>${k}</code>`), ', ')
              : html`<span class="muted">—</span>`;
          const isRepoFile = f.resourceKind === 'gitops_manifest' || f.resourceKind === 'terraform_file';
          const actionHtml = isRepoFile
            ? html`<a href="${buildVscodeFileUri(f.resourceName)}" class="btn-ceramic">Open in VSCode ↗</a>`
            : html`<span class="muted">${f.source}</span>`;

          return html`
            <tr>
              <td>
                <code>${f.resourceName}</code>
                <div class="muted" style="font-size: 0.72rem;">${f.resourceKind} · ${f.environment}</div>
              </td>
              <td><code>${f.ruleId}</code></td>
              <td><span class="pill ${pillClass}">${f.status}</span></td>
              <td>${missingText}</td>
              <td>${actionHtml}</td>
            </tr>
          `;
        })
  );

  // 3. Full Audit Log
  const auditTbody = document.getElementById('audit-tbody')!;
  setHtml(
    auditTbody,
    (current.auditLogs ?? [])
      .filter((a) => envFilter === 'all' || a.environment === envFilter || a.environment === 'all')
      .map((a) => {
        const isFailed = a.action === 'cli.run.failed';
        const isPassed = a.action === 'cli.run.passed';
        const pillClass = isFailed ? 'pill-fail' : isPassed ? 'pill-ok' : '';
        const tail = typeof a.metadata?.output_tail === 'string' ? a.metadata.output_tail : '—';
        return html`
          <tr>
            <td class="muted">${new Date(a.createdAt).toLocaleString()}</td>
            <td>${a.actorEmail}</td>
            <td><span class="pill ${pillClass}">${a.action}</span></td>
            <td><code>${a.target}</code></td>
            <td>${a.environment}</td>
            <td class="muted" style="font-size: 0.78rem;">${tail}</td>
          </tr>
        `;
      })
  );
}

document.querySelectorAll<HTMLButtonElement>('button[data-policy-filter]').forEach((btn) => {
  btn.addEventListener('click', () => {
    const next = btn.dataset.policyFilter as 'all' | 'issues' | 'pass' | undefined;
    if (!next) return;
    policyFilter = next;
    document.querySelectorAll<HTMLButtonElement>('button[data-policy-filter]').forEach((b) => {
      b.classList.toggle('btn-subtle', b !== btn);
    });
    render();
  });
});

document.getElementById('run-audit-btn')?.addEventListener('click', async (e) => {
  const btn = e.currentTarget as HTMLButtonElement;
  const orig = btn.textContent;
  btn.disabled = true;
  btn.textContent = 'Scanning...';
  try {
    const res = await fetch('/api/v1/audit/run', { method: 'POST' });
    if (res.ok) {
      await reload();
    }
  } finally {
    btn.disabled = false;
    btn.textContent = orig;
  }
});

bindSharedShellEvents(() => state, render);
reload();
