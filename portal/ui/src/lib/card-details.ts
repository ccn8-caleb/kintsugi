// What a summary card opens to: the items behind its number, as a short list.
// No DOM or requests here (scripts/overview.ts has those), so it's unit tested.
import { formatBytes, type AuditEntry, type AuditFindingsResponse, type AuditRun, type GitHubPullRequest, type InvalidValue, type PipelineRun } from './api';
import type { HostingCost } from './dashboard';
import { html, joinHtml, type SafeHtml } from './html';
import { formatStepDuration, outcomePill, runLabel } from './pipelines';
import { ciPill, reviewPill, safeHref } from './repositories';
import { containerLabel, containerTone, findingTone, pill } from './status';
import type { SummaryCard } from './summary-cards';
import type { Workload } from './workloads';

/** Long lists stop here; the page behind the card has the rest. */
export const MAX_ITEMS = 25;

const when = (iso: string) => new Date(iso).toLocaleString();

// ---- Around the list -------------------------------------------------------------

const PAGES: Record<string, [string, string]> = {
  containers: ['/containers', 'Platform Containers'],
  container_cpu: ['/containers', 'Platform Containers'],
  container_memory: ['/containers', 'Platform Containers'],
  container_network: ['/containers', 'Platform Containers'],
  container_disk_io: ['/containers', 'Platform Containers'],
  host_memory: ['/containers', 'Platform Containers'],
  host_load: ['/containers', 'Platform Containers'],
  host_capacity: ['/containers', 'Platform Containers'],
  docker_disk: ['/containers', 'Platform Containers'],
  policy_violations: ['/audits', 'Audits & Policy'],
  compliance: ['/audits', 'Audits & Policy'],
  last_scan: ['/audits', 'Audits & Policy'],
  audit_events: ['/audits', 'the full audit log'],
  sign_ins: ['/audits', 'the full audit log'],
  pipelines: ['/pipelines', 'Pipelines'],
  pull_requests: ['/repositories', 'Repositories'],
  templates: ['/templates', 'Templates'],
  users: ['/settings#users', 'Users & Access'],
  monthly_cost: ['/settings#costs', 'cost settings'],
};

/** The figure in full, whatever is behind it, and a link to the page with more. */
export function cardBody(c: SummaryCard, role: string | undefined, behind?: SafeHtml): SafeHtml {
  // Users & Access is an admin tab; others would land on another one.
  const page = c.id === 'users' && role !== 'admin' ? undefined : PAGES[c.id];
  return html`
    <div class="card-figure tone-${c.tone}">
      <strong class="stat-value">${c.value}</strong>
      ${c.subject ? html`<div>${c.subject.label} <code>${c.subject.name}</code> <strong>${c.subject.value}</strong></div>` : ''}
      ${c.detail ? html`<div class="muted">${c.detail}</div>` : ''}
    </div>
    ${behind ?? ''}
    ${page ? html`<p><a href="${page[0]}" class="btn-ceramic btn-subtle">Open ${page[1]} →</a></p>` : ''}
  `;
}

function list(heading: string, items: SafeHtml[], empty: string): SafeHtml {
  const more = items.length - MAX_ITEMS;
  return html`
    <section class="detail-section">
      <h4>${heading}</h4>
      ${items.length === 0 ? html`<p class="muted">${empty}</p>` : html`<ul class="detail-list">${items.slice(0, MAX_ITEMS)}</ul>`}
      ${more > 0 ? html`<p class="muted meta">And ${more} more.</p>` : ''}
    </section>
  `;
}

const item = (main: SafeHtml, state: SafeHtml | string, meta: SafeHtml | string) =>
  html`<li><div class="detail-item"><span>${main}</span>${state}</div><div class="muted meta">${meta}</div></li>`;

// ---- Containers -------------------------------------------------------------------

export type ContainerOrder = 'state' | 'cpu' | 'memory';

const URGENCY = { fail: 0, warn: 1, neutral: 2, ok: 3 };

export function orderContainers(workloads: Workload[], by: ContainerOrder): Workload[] {
  const name = (a: Workload, b: Workload) => a.name.localeCompare(b.name);
  const figure = (w: Workload) => (by === 'cpu' ? w.resources?.cpuPercent : w.resources?.memoryBytes) ?? -1;
  return [...workloads].sort((a, b) =>
    by === 'state' ? URGENCY[containerTone(a)] - URGENCY[containerTone(b)] || name(a, b) : figure(b) - figure(a) || name(a, b)
  );
}

const CONTAINER_HEADING: Record<ContainerOrder, string> = {
  state: 'Watched containers',
  cpu: 'Watched containers, most CPU first',
  memory: 'Watched containers, most memory first',
};

/** Each name is a button that opens the container's own details (data-open-container). */
export function containersBody(workloads: Workload[], by: ContainerOrder): SafeHtml {
  return list(
    CONTAINER_HEADING[by],
    orderContainers(workloads, by).map((w) => {
      const s = w.resources;
      const usage = s ? `${s.partial ? '' : `CPU ${s.cpuPercent.toFixed(1)}% · `}memory ${formatBytes(s.memoryBytes)} · ` : '';
      return item(
        html`<button type="button" class="link-button" data-open-container="${w.id}">${w.name}</button>`,
        pill(containerLabel(w), containerTone(w)),
        `${usage}${w.status}`
      );
    }),
    'No containers labelled kintsugi.watch=true.'
  );
}

// ---- Policy -----------------------------------------------------------------------

/** Violations first, then drift. */
export function findingsBody(data: AuditFindingsResponse): SafeHtml {
  const rank = { violation: 0, drift: 1, pass: 2 };
  const failing = data.findings.filter((f) => f.status !== 'pass').sort((a, b) => rank[a.status] - rank[b.status]);
  return list(
    'Not passing',
    failing.map((f) => {
      const invalid = Array.isArray(f.details?.invalid) ? (f.details.invalid as InvalidValue[]) : [];
      const why = [
        f.missingKeys.length > 0 ? html`missing ${joinHtml(f.missingKeys.map((k) => html`<code>${k}</code>`), ', ')}` : null,
        ...invalid.map((v) => html`<code>${v.key}=${v.value}</code>, expected ${v.expected}`),
        typeof f.details?.reason === 'string' && f.details.reason ? f.details.reason : null,
      ].filter((x) => x !== null);
      return item(
        html`<code>${f.resourceName}</code>`,
        pill(f.status, findingTone(f.status)),
        html`${f.ruleId} · ${f.environment}${why.length > 0 ? html` · ${joinHtml(why, '; ')}` : ''}`
      );
    }),
    data.findings.length === 0 ? 'No scan results yet.' : 'Every checked resource passes.'
  );
}

export function scansBody(runs: AuditRun[]): SafeHtml {
  return list(
    'Latest scans',
    [...runs]
      .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
      .map((r) =>
        item(
          html`<code>${r.source}</code>`,
          r.exitCode === 0 ? pill('passed', 'ok') : pill('violations', 'fail'),
          html`${when(r.createdAt)} · ${r.actor} · ${r.environment}<br />${r.summary}${r.warnings.map((w) => html`<br />⚠ ${w}`)}`
        )
      ),
    'No scans yet.'
  );
}

// ---- Delivery ---------------------------------------------------------------------

/** The card's runs, failed ones first. `count` is the card's number: the API's page may go further back. */
export function pipelineRunsBody(runs: PipelineRun[], count: number): SafeHtml {
  const recent = runs.slice(0, count);
  const failed = recent.filter((r) => r.outcome === 'failed');
  return list(
    'Runs, failed first',
    [...failed, ...recent.filter((r) => r.outcome !== 'failed')].map((r) =>
      item(
        html`<a href="/pipelines?${new URLSearchParams({ repository: r.repository, run: r.runKey }).toString()}">${r.repository} · ${runLabel(r.runKey)}</a>`,
        outcomePill(r.outcome),
        html`${when(r.started)}${r.ref ? html` · <code>${r.ref}</code>` : ''} · ${r.steps} steps${r.failed > 0 ? `, ${r.failed} failed` : ''} in ${formatStepDuration(r.wallMs)} · slowest ${r.slowest} (${formatStepDuration(r.slowestMs)})`
      )
    ),
    'No runs in the last 7 days.'
  );
}

/** Failing CI first, then the most recently updated. */
export function pullRequestsBody(pulls: GitHubPullRequest[]): SafeHtml {
  const sorted = [...pulls].sort((a, b) => Number(b.ciState === 'failure') - Number(a.ciState === 'failure') || b.updatedAt.localeCompare(a.updatedAt));
  return list(
    'Open pull requests',
    sorted.map((p) => {
      const href = safeHref(p.htmlUrl);
      const title = `#${p.number} ${p.title}`;
      return item(
        href ? html`<a href="${href}" target="_blank" rel="noopener noreferrer">${title}</a>` : html`${title}`,
        html`<span class="btn-row nowrap">${reviewPill(p)} ${ciPill(p.ciState)}</span>`,
        html`${p.repository} · ${p.author} · <code>${p.headRef}</code> → <code>${p.baseRef}</code>`
      );
    }),
    'No open pull requests.'
  );
}

// ---- Portal -----------------------------------------------------------------------

/** The card's newest entries; `count` is its number. `next` says the log goes on past this page. */
export function auditLogBody(entries: AuditEntry[], count: number, signInsOnly: boolean, next: boolean): SafeHtml {
  const shown = entries.filter((e) => !signInsOnly || e.action === 'auth.login').slice(0, count);
  return html`
    ${list(
      signInsOnly ? 'Sign-ins, newest first' : 'Entries, newest first',
      shown.map((e) => item(html`${e.actorEmail}`, html`<code>${e.action}</code>`, `${when(e.createdAt)} · ${e.target} · ${e.environment}`)),
      count === 0 ? 'None in the last 24 hours.' : 'Not among the latest entries.'
    )}
    ${next && shown.length < count ? html`<p class="muted meta">From the latest ${entries.length} audit log entries. Older ones are in the full log.</p>` : ''}
  `;
}

export function costBody(cost: HostingCost, energyKwh: number): SafeHtml {
  const money = (v: number) => `${v.toFixed(2)} ${cost.currency}`;
  return html`
    <section class="detail-section">
      <h4>How it adds up</h4>
      <dl class="kv">
        <dt>Power draw</dt><dd>${cost.powerWatts} W, ${energyKwh.toFixed(0)} kWh a month</dd>
        <dt>Electricity</dt><dd>${money(energyKwh * cost.pricePerKwh)} at ${cost.pricePerKwh} ${cost.currency} per kWh</dd>
        <dt>Fixed costs</dt><dd>${money(cost.fixedMonthly)}${cost.fixedNote ? ` (${cost.fixedNote})` : ''}</dd>
      </dl>
    </section>
  `;
}
