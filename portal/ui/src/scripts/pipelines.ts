// portal/ui/src/scripts/pipelines.ts — pipeline runs from bh run reports,
// one run's records, and each step's time over recent runs.
import { fetchPipelineRun, fetchPipelineRuns, fetchPipelineSteps, type PipelineRecord, type PipelineRun } from '../lib/api';
import { html, setHtml, type SafeHtml } from '../lib/html';
import { formatCommand, formatStepDuration, formatSummary, groupRecords, outcomePill, runLabel } from '../lib/pipelines';
import { sparkline } from '../lib/sparkline';
import { pill } from '../lib/status';

const byId = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;
const when = (iso: string) => new Date(iso).toLocaleString();

let runs: PipelineRun[] = [];
let next: string | null = null;
let repository = '';
let failedOnly = false;
let repositories: string[] = [];

// ---- Runs ---------------------------------------------------------------------------

function refCell(r: PipelineRun): SafeHtml {
  if (!r.ref && !r.commit) return html`<span class="muted">—</span>`;
  return html`<code>${r.ref}${r.commit ? `@${r.commit.slice(0, 7)}` : ''}</code>`;
}

function renderRuns(): void {
  const tbody = byId('runs-tbody');
  if (runs.length === 0) {
    setHtml(
      tbody,
      html`<tr>
        <td colspan="8" class="muted">
          ${failedOnly ? 'No failed runs.' : html`No pipeline runs yet. Upload a bh report with <code>kintsugi-audit upload-bh-report</code>.`}
        </td>
      </tr>`,
    );
  } else {
    setHtml(
      tbody,
      runs.map(
        (r, i) => html`
          <tr>
            <td class="muted">
              ${when(r.started)}
              <div class="meta">${runLabel(r.runKey)}</div>
            </td>
            <td><code>${r.repository}</code></td>
            <td>${refCell(r)}</td>
            <td>${outcomePill(r.outcome)}</td>
            <td>${r.steps}${r.failed > 0 ? html`<div class="meta">${r.failed} failed</div>` : ''}</td>
            <td>${formatStepDuration(r.wallMs)}</td>
            <td>
              ${r.slowest}
              <div class="meta">${formatStepDuration(r.slowestMs)}</div>
            </td>
            <td>
              <div class="btn-row nowrap">
                <button type="button" class="btn-ceramic btn-subtle" data-run="${i}">Steps</button>
                ${r.url ? html`<a class="btn-ceramic btn-subtle" href="${r.url}" target="_blank" rel="noopener noreferrer">CI run ↗</a>` : ''}
              </div>
            </td>
          </tr>
        `,
      ),
    );
  }
  byId('runs-load-more').hidden = next === null;
}

function renderRepoFilter(): void {
  const select = byId<HTMLSelectElement>('repo-filter');
  setHtml(select, [html`<option value="">All repositories</option>`, repositories.map((r) => html`<option value="${r}">${r}</option>`)]);
  select.value = repository;
}

async function loadRuns(more = false): Promise<void> {
  const page = await fetchPipelineRuns({
    repository,
    failedOnly,
    before: more ? next : null,
  });
  if (!page) return;
  runs = more ? runs.concat(page.runs) : page.runs;
  next = page.next;
  repositories = page.repositories;
  renderRepoFilter();
  renderRuns();
}

// ---- One run ------------------------------------------------------------------------

function recordDetails(r: PipelineRecord): SafeHtml {
  const summary = formatSummary(r.summary);
  return html`
    <code>${formatCommand(r)}</code>
    ${summary ? html`<div>${pill(summary, r.summary.failed ? 'fail' : 'neutral')}</div>` : ''}
    <div class="meta">
      exit ${r.exitCode}${r.signal ? ` (${r.signal})` : ''}${r.job ? ` · job ${r.job}` : ''}${r.bhVersion ? ` · bh ${r.bhVersion}` : ''}
    </div>
    ${r.error ? html`<div class="meta">${r.error}</div>` : ''}
  `;
}

function renderRecords(records: PipelineRecord[]): SafeHtml[] {
  return groupRecords(records).flatMap((g) => {
    const rows = g.records.map(
      (r) => html`
        <tr>
          <td>${g.records.length > 1 ? html`<span class="muted">↳</span> ` : ''}${r.name}</td>
          <td><code>${r.dir}</code></td>
          <td>${outcomePill(r.outcome)}</td>
          <td>${formatStepDuration(r.durationMs)}</td>
          <td class="meta">${recordDetails(r)}</td>
        </tr>
      `,
    );
    if (g.records.length === 1) return rows;
    const failed = g.records.filter((r) => r.outcome === 'failed' || r.outcome === 'error').length;
    const total = g.records.reduce((sum, r) => sum + r.durationMs, 0);
    const heading = html`
      <tr>
        <td colspan="5">
          <strong>${g.name}</strong>
          <span class="muted">· ${g.records.length} directories · ${formatStepDuration(total)}</span>
          ${failed > 0 ? pill(`${failed} failed`, 'fail') : pill('all ok', 'ok')}
        </td>
      </tr>
    `;
    return [heading, ...rows];
  });
}

async function showRun(repo: string, runKey: string): Promise<void> {
  const detail = await fetchPipelineRun(repo, runKey);
  if (!detail) return;
  const section = byId('run-section');
  section.hidden = false;
  byId('run-title').textContent = `${repo} · ${runLabel(runKey)}`;
  byId('run-meta').textContent = [
    when(detail.run.started),
    detail.run.ref && `ref ${detail.run.ref}`,
    detail.run.commit && `commit ${detail.run.commit.slice(0, 12)}`,
    `${detail.run.steps} records in ${formatStepDuration(detail.run.wallMs)}`,
  ]
    .filter(Boolean)
    .join(' · ');
  const link = byId<HTMLAnchorElement>('run-link');
  link.hidden = !detail.run.url;
  if (detail.run.url) link.href = detail.run.url;
  setHtml(byId('records-tbody'), renderRecords(detail.records));
  section.scrollIntoView({ behavior: 'smooth', block: 'start' });
}

// ---- Steps over time ----------------------------------------------------------------

async function loadSteps(): Promise<void> {
  const repo = repository || repositories[0] || '';
  const tbody = byId('steps-tbody');
  byId('steps-scope').textContent = repo ? `${repo} · last 30 runs` : '';
  if (!repo) {
    setHtml(
      tbody,
      html`<tr>
        <td colspan="5" class="muted">No runs yet.</td>
      </tr>`,
    );
    return;
  }
  const res = await fetchPipelineSteps(repo);
  if (!res) return;
  setHtml(
    tbody,
    res.steps.length === 0
      ? html`<tr>
          <td colspan="5" class="muted">No runs yet.</td>
        </tr>`
      : res.steps.map(
          (s) => html`
            <tr>
              <td>${s.name}</td>
              <td>${formatStepDuration(s.medianMs)}</td>
              <td>${formatStepDuration(s.p90Ms)}</td>
              <td>${s.failed > 0 ? pill(`${s.failed} of ${s.runs}`, 'fail') : html`<span class="muted">0 of ${s.runs}</span>`}</td>
              <td>${sparkline(s.durations, { minTop: 1000 }, `${s.name}: time per run, oldest first`)}</td>
            </tr>
          `,
        ),
  );
}

// ---- Wiring -------------------------------------------------------------------------

async function reload(): Promise<void> {
  byId('run-section').hidden = true;
  await loadRuns();
  await loadSteps();
}

byId('runs-tbody').addEventListener('click', (e) => {
  const button = (e.target as HTMLElement).closest<HTMLButtonElement>('button[data-run]');
  const run = button ? runs[Number(button.dataset.run)] : undefined;
  if (run) void showRun(run.repository, run.runKey);
});
byId('runs-load-more').addEventListener('click', () => void loadRuns(true));
byId('repo-filter').addEventListener('change', (e) => {
  repository = (e.target as HTMLSelectElement).value;
  void reload();
});
document.querySelectorAll<HTMLButtonElement>('[data-outcome-filter]').forEach((b) =>
  b.addEventListener('click', () => {
    failedOnly = b.dataset.outcomeFilter === 'failed';
    document.querySelectorAll<HTMLButtonElement>('[data-outcome-filter]').forEach((x) => x.classList.toggle('btn-subtle', x !== b));
    void reload();
  }),
);

// ?repository=…&run=… (from the Repositories page) opens that run.
const params = new URLSearchParams(window.location.search);
repository = params.get('repository') ?? '';
const linkedRun = params.get('run');
void reload().then(() => {
  if (repository && linkedRun) void showRun(repository, linkedRun);
});
