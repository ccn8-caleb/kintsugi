// portal/ui/src/scripts/repositories.ts — GitHub repositories, their open pull
// requests, branches without one, release state, and a commit's CI runs.
import {
  fetchGitHubRepositories,
  fetchGitHubRepository,
  fetchMe,
  fetchOpenPullRequests,
  type GitHubPullRequest,
  type GitHubRepository,
  type GitHubRepositoryDetail,
} from '../lib/api';
import { html, setHtml, type SafeHtml } from '../lib/html';
import { intervalLabel } from '../lib/github-sync';
import { formatStepDuration } from '../lib/pipelines';
import { ago, branchNote, ciPill, pullsByRepository, reviewPill, runPill, runsFor, safeHref, sortRepositories } from '../lib/repositories';
import { pill } from '../lib/status';

const byId = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;
const when = (iso: string | null) => (iso ? new Date(iso).toLocaleString() : '—');

let repos: GitHubRepository[] = [];
let enabled = false;
let pulls = new Map<string, GitHubPullRequest[]>();
const details = new Map<string, GitHubRepositoryDetail>();

/** A link when GitHub's URL is http(s), plain text otherwise. */
function link(url: string, text: SafeHtml | string): SafeHtml {
  const href = safeHref(url);
  return href ? html`<a href="${href}" target="_blank" rel="noopener noreferrer">${text}</a>` : html`${text}`;
}

// ---- Cards --------------------------------------------------------------------------

function pullRow(r: GitHubRepository, p: GitHubPullRequest): SafeHtml {
  const fork = p.headRepository && p.headRepository.toLowerCase() !== r.fullName.toLowerCase();
  return html`
    <tr>
      <td>${link(p.htmlUrl, `#${p.number}`)}</td>
      <td>
        ${p.title}
        <div class="meta">
          ${p.author} · <code>${fork ? `${p.headRepository}:` : ''}${p.headRef}</code> → <code>${p.baseRef}</code> · updated ${ago(p.updatedAt)}
        </div>
      </td>
      <td>${reviewPill(p)}</td>
      <td>
        <button type="button" class="pill-button" data-runs="${r.fullName}" data-sha="${p.headSha}" data-label="#${p.number} ${p.title}" title="Show this pull request's runs">
          ${ciPill(p.ciState)}
        </button>
      </td>
    </tr>
  `;
}

function card(r: GitHubRepository): SafeHtml {
  const open = pulls.get(r.fullName.toLowerCase()) ?? [];
  const unreleased = r.unreleasedCommits ?? 0;
  const idle = r.branchesWithoutPullRequest;
  return html`
    <section class="card repo-card" data-repo="${r.fullName}">
      <div class="section-heading">
        <span>${link(r.htmlUrl, r.fullName)}</span>
        <div class="btn-row nowrap">
          ${r.private ? pill('private', 'warn') : ''} ${r.archived ? pill('archived', 'neutral') : ''}
          <button
            type="button"
            class="pill-button"
            data-runs="${r.fullName}"
            data-branch="${r.defaultBranch}"
            data-label="${r.defaultBranch}"
            title="Show the runs on ${r.defaultBranch}"
          >
            ${ciPill(r.defaultBranchCi)}
          </button>
        </div>
      </div>
      <p class="meta repo-facts">
        <span>default <code>${r.defaultBranch}</code></span>
        <span>${r.latestRelease ? `release ${r.latestRelease}` : r.latestTag ? `tag ${r.latestTag}` : 'no release yet'}</span>
        ${unreleased > 0 ? html`<span>${pill(`${unreleased} ${unreleased === 1 ? 'commit' : 'commits'} waiting to be released`, 'warn')}</span>` : ''}
        <span>${r.branches} ${r.branches === 1 ? 'branch' : 'branches'}</span>
        <span>source <code>${r.source}</code></span>
      </p>
      ${r.syncError
        ? html`<p class="meta repo-error">${pill('sync failed', 'fail')} ${r.syncError}</p>`
        : html`<p class="meta">Synced ${ago(r.syncedAt)}</p>`}
      ${open.length > 0
        ? html`
            <div class="table-wrap">
              <table class="repo-pulls">
                <thead>
                  <tr>
                    <th>PR</th>
                    <th>Title</th>
                    <th>Review</th>
                    <th>CI</th>
                  </tr>
                </thead>
                <tbody>
                  ${open.map((p) => pullRow(r, p))}
                </tbody>
              </table>
            </div>
          `
        : html`<p class="muted">No open pull requests.</p>`}
      ${idle.length > 0
        ? html`
            <details class="repo-branches">
              <summary>${idle.length} ${idle.length === 1 ? 'branch' : 'branches'} without a pull request</summary>
              <ul>
                ${idle.map(
                  (b) => html`<li>
                    <code>${b.name}</code> <span class="meta">${branchNote(b)}</span>
                    <button type="button" class="btn-ceramic btn-subtle btn-small" data-runs="${r.fullName}" data-sha="${b.headSha}" data-label="${b.name}">
                      Runs
                    </button>
                  </li>`,
                )}
              </ul>
            </details>
          `
        : ''}
    </section>
  `;
}

function render(): void {
  const cards = byId('repo-cards');
  if (repos.length === 0) {
    setHtml(cards, '');
    return;
  }
  setHtml(cards, sortRepositories(repos).map(card));
}

// ---- Runs ---------------------------------------------------------------------------

async function detail(fullName: string): Promise<GitHubRepositoryDetail | null> {
  const known = details.get(fullName);
  if (known) return known;
  const d = await fetchGitHubRepository(fullName);
  if (d) details.set(fullName, d);
  return d;
}

async function showRuns(fullName: string, label: string, sha: string, branch: string): Promise<void> {
  const d = await detail(fullName);
  if (!d) return;
  // The default branch's head isn't in the list response: take it from the branches.
  const head = sha || d.branches.find((b) => b.name === branch)?.headSha || '';
  const runs = head ? runsFor(d.runs, head) : [];
  byId('repo-runs-title').textContent = `${fullName} · ${label}`;
  byId('repo-runs-meta').textContent = head ? `Actions runs on commit ${head.slice(0, 12)}, newest first.` : 'No commit to show runs for.';
  setHtml(
    byId('repo-runs-tbody'),
    runs.length === 0
      ? html`<tr>
          <td colspan="5" class="muted">No runs recorded for this commit.</td>
        </tr>`
      : runs.map(
          (run) => html`
            <tr>
              <td>
                ${run.workflow}
                <div class="meta">${run.event}${run.fromFork ? ' · from a fork' : ''}</div>
              </td>
              <td>${runPill(run)}</td>
              <td class="muted">${when(run.startedAt)}</td>
              <td>
                ${run.jobs.length === 0
                  ? html`<span class="muted">—</span>`
                  : html`<ul class="repo-jobs">
                      ${run.jobs.map((j) => {
                        const ms = j.startedAt && j.completedAt ? Date.parse(j.completedAt) - Date.parse(j.startedAt) : -1;
                        return html`<li>${runPill(j)} ${j.name}${ms >= 0 ? html` <span class="meta">${formatStepDuration(ms)}</span>` : ''}</li>`;
                      })}
                    </ul>`}
              </td>
              <td>
                <div class="btn-row nowrap">
                  ${run.pipelineRunKey
                    ? html`<a class="btn-ceramic btn-subtle" href="/pipelines?${new URLSearchParams({ repository: fullName, run: run.pipelineRunKey }).toString()}">bh steps</a>`
                    : ''}
                  ${safeHref(run.htmlUrl) ? html`<a class="btn-ceramic btn-subtle" href="${safeHref(run.htmlUrl)}" target="_blank" rel="noopener noreferrer">Run ↗</a>` : ''}
                </div>
              </td>
            </tr>
          `,
        ),
  );
  const section = byId('repo-runs');
  section.hidden = false;
  section.scrollIntoView({ behavior: 'smooth', block: 'start' });
}

// ---- Loading and syncing ------------------------------------------------------------

async function load(): Promise<void> {
  const [list, open] = await Promise.all([fetchGitHubRepositories(), fetchOpenPullRequests()]);
  if (!list || !open) return;
  repos = list.repositories;
  enabled = list.enabled;
  pulls = pullsByRepository(open.pullRequests);
  details.clear();
  const off = byId('repo-off');
  off.hidden = list.enabled && repos.length > 0;
  off.textContent = !list.enabled
    ? (list.message ?? 'GitHub sync is off.')
    : 'No repositories synced yet. The first scheduled sync runs a minute after the portal starts.';
  const last = repos
    .map((r) => r.syncedAt)
    .filter((s): s is string => !!s)
    .sort()
    .pop();
  byId('repo-sync-status').textContent = list.enabled
    ? [`${repos.length} ${repos.length === 1 ? 'repository' : 'repositories'}`, `syncs ${intervalLabel(list.syncIntervalMinutes).toLowerCase()}`, last ? `last ${ago(last)}` : '']
        .filter(Boolean)
        .join(' · ')
    : '';
  render();
}

async function syncNow(): Promise<void> {
  const button = byId<HTMLButtonElement>('repo-sync');
  const message = byId('repo-sync-message');
  button.disabled = true;
  message.textContent = 'Syncing… a sync with little to read takes seconds, a first one minutes.';
  try {
    const res = await fetch('/api/v1/github/sync', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
    const body = (await res.json().catch(() => ({}))) as { error?: string; results?: { error?: string }[] };
    if (res.status === 202) {
      message.textContent = 'Still syncing in the background. Reload the page in a minute or two.';
    } else if (!res.ok) {
      message.textContent = body.error ?? `Sync failed (HTTP ${res.status}).`;
    } else {
      const failed = (body.results ?? []).filter((r) => r.error).length;
      message.textContent = failed > 0 ? `Synced, ${failed} with errors: see the cards.` : 'Synced.';
    }
    await load();
  } finally {
    button.disabled = false;
  }
}

// ---- Wiring -------------------------------------------------------------------------

byId('repo-cards').addEventListener('click', (e) => {
  const button = (e.target as HTMLElement).closest<HTMLButtonElement>('button[data-runs]');
  if (!button) return;
  const { runs, label, sha, branch } = button.dataset;
  if (runs) void showRuns(runs, label ?? '', sha ?? '', branch ?? '');
});
byId('repo-runs-close').addEventListener('click', () => {
  byId('repo-runs').hidden = true;
});
byId('repo-sync').addEventListener('click', () => void syncNow());

void load().then(async () => {
  const me = await fetchMe();
  // Operators and admins may ask for a sync (the server checks the role too).
  byId('repo-sync').hidden = !enabled || !me || me.role === 'viewer';
});
