// Settings → Policies (Policy Studio): repository rules (.kintsugi/policies),
// drafted and reviewed here, landed in a checkout through the VSCode bridge.
// Design: docs/design/policy-studio.md. The server enforces every permission;
// the UI only hides what a role can't do.
import type { Operator, PolicyRule } from '../lib/api';
import { envTag, fetchEnvironments, knownEnvironments } from '../lib/environments';
import { html, setHtml, type SafeHtml } from '../lib/html';
import { openTextModal } from '../lib/modal';
import { pill, type Tone } from '../lib/status';

type Scope = PolicyRule['scope'];
type Definition = Omit<PolicyRule, 'revision' | 'file'>;

interface PolicyChange {
  id: string;
  ruleId: string;
  action: 'upsert' | 'delete';
  definition?: Definition;
  baseRevision: string;
  status: 'draft' | 'in_review' | 'approved' | 'landed' | 'withdrawn';
  reviewNote?: string;
  createdBy: string;
  reviewedBy?: string;
  updatedAt: string;
}

interface PolicyEntry {
  id: string;
  rule?: PolicyRule;
  change?: PolicyChange;
  state: 'active' | 'draft' | 'in_review' | 'approved';
  stale: boolean;
}

interface PoliciesResponse {
  rules: PolicyEntry[];
  problems: string[];
  found: boolean;
  recent: PolicyChange[];
  dir: string;
}

interface DryRunSide {
  counts: Partial<Record<'pass' | 'drift' | 'violation', number>>;
  findings: { ruleId: string; resourceKind: string; resourceName: string; status: string; missingKeys: string[]; details?: Record<string, unknown> }[];
  summary: string;
  warnings: string[];
}

interface DryRun {
  environment: string;
  yaml: string;
  proposed: DryRunSide;
  current?: DryRunSide;
  newlyFailing?: string[];
  fixed?: string[];
}

const SCOPES: { value: Scope; label: string; kinds: string }[] = [
  { value: 'k8s_label', label: 'Kubernetes labels (gitops/)', kinds: 'Kubernetes kinds, e.g. Deployment, StatefulSet' },
  { value: 'terraform_tag', label: 'Terraform tags (infra/, terraform/)', kinds: 'Resource types, e.g. aws_s3_*, google_storage_bucket' },
  { value: 'docker_label', label: 'Docker container labels', kinds: '"container" (Docker has one kind)' },
  { value: 'fleet_alignment', label: 'Fleet alignment (reported by clusters)', kinds: 'Not used' },
];

const STATE: Record<PolicyEntry['state'], [string, Tone]> = {
  active: ['Active', 'ok'],
  draft: ['Draft', 'neutral'],
  in_review: ['In review', 'warn'],
  approved: ['Approved · not in repo yet', 'warn'],
};

const RANK: Record<string, number> = { viewer: 0, operator: 1, admin: 2 };
const $ = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;

let me: Operator;
let data: PoliciesResponse | null = null;

const canDraft = () => RANK[me.role] >= RANK.operator;
const isAdmin = () => me.role === 'admin';
const canEdit = (c: PolicyChange) => isAdmin() || c.createdBy.toLowerCase() === me.email.toLowerCase();

async function api<T>(method: string, url: string, body?: unknown): Promise<{ ok: boolean; status: number; data: T & { error?: string; problems?: string[] } }> {
  const res = await fetch(url, {
    method,
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const json = await res.json().catch(() => ({}));
  return { ok: res.ok, status: res.status, data: json };
}

// ---------- list ----------

function checksSummary(d: Definition | undefined): SafeHtml {
  if (!d) return html`<span class="muted">—</span>`;
  const keys = d.require.map((q) => html`<code>${q.key}</code>${q.oneOf?.length ? html`<span class="muted"> ∈ ${q.oneOf.join(', ')}</span>` : ''}${q.pattern ? html`<span class="muted"> ~ ${q.pattern}</span>` : ''}`);
  const scope = SCOPES.find((s) => s.value === d.scope)?.label.split(' (')[0] ?? d.scope;
  const filled = (m?: Definition['match']) => [...(m?.kinds ?? []), ...(m?.names ?? []), ...(m?.namespaces ?? [])].length > 0;
  const narrowed = filled(d.match) || filled(d.exclude);
  return html`<div class="muted meta">${scope}${narrowed ? ' · narrowed' : ''}</div><div class="policy-keys">${keys.map((k, i) => html`${i ? ', ' : ''}${k}`)}</div>`;
}

function stateCell(e: PolicyEntry): SafeHtml {
  const [label, tone] = STATE[e.state];
  const deleting = e.change?.action === 'delete';
  return html`
    ${pill(deleting && e.state !== 'active' ? `${label} · retire` : label, tone)}
    ${e.stale ? html`<div><span class="privilege-badge" title="The repository file changed since this change was drafted">⚠ Edited in repo</span></div>` : ''}
    ${e.change ? html`<div class="muted meta">by ${e.change.createdBy}</div>` : ''}
  `;
}

function renderList(): void {
  if (!data) return;
  const d = data;
  $('policy-new').hidden = !canDraft();
  const problems = $('policy-problems');
  problems.hidden = d.problems.length === 0;
  setHtml(problems, html`<strong>Skipped rule files</strong> (fix them in the repository):<ul>${d.problems.map((p) => html`<li>${p}</li>`)}</ul>`);

  setHtml(
    $('policy-tbody'),
    d.rules.length === 0
      ? html`<tr><td colspan="6" class="muted">No rules yet${d.found ? '' : html` (<code>${d.dir}</code> does not exist in the scanned checkout)`}.</td></tr>`
      : d.rules.map((e) => {
          const def = e.change?.definition ?? e.rule;
          const severity = def?.severity;
          return html`
            <tr>
              <td>
                <button type="button" class="link-button" data-open="${e.id}">${e.id}</button>
                ${def ? html`<div class="muted meta">${def.description}</div>` : ''}
                ${def && !def.enabled ? html`<div>${pill('disabled', 'neutral')}</div>` : ''}
              </td>
              <td>${checksSummary(def)}</td>
              <td>${def ? (def.environment === 'all' ? html`<span class="muted">All</span>` : envTag(def.environment)) : ''}</td>
              <td>${severity ? pill(severity, severity === 'block' ? 'fail' : severity === 'warn' ? 'warn' : 'neutral') : ''}</td>
              <td>${stateCell(e)}</td>
              <td><button type="button" class="btn-ceramic btn-subtle" data-open="${e.id}">${e.change && canDraft() ? 'Open change' : canDraft() ? 'Edit' : 'View'}</button></td>
            </tr>
          `;
        })
  );

  const recent = $('policy-recent');
  recent.hidden = d.recent.length === 0;
  setHtml(
    $('policy-recent-list'),
    d.recent.map(
      (c) => html`<li><code>${c.ruleId}</code> ${c.action === 'delete' ? 'retired' : 'changed'} by ${c.createdBy}: ${pill(c.status, c.status === 'landed' ? 'ok' : 'neutral')} <span class="muted meta">${new Date(c.updatedAt).toLocaleString()}</span></li>`
    )
  );
}

async function load(): Promise<void> {
  const res = await api<PoliciesResponse>('GET', '/api/v1/policies');
  if (!res.ok) {
    setHtml($('policy-tbody'), html`<tr><td colspan="6" class="form-error">Could not load the rules (HTTP ${res.status}).</td></tr>`);
    return;
  }
  data = res.data;
  renderList();
}

// ---------- editor ----------

interface EditorState {
  entry?: PolicyEntry; // undefined: a new rule
  def: Definition;
}

let editor: EditorState | null = null;

const blankRule = (): Definition => ({
  id: '',
  description: '',
  scope: 'k8s_label',
  environment: 'all',
  severity: 'warn',
  enabled: true,
  match: {},
  require: [{ key: '' }],
});

const list = (v: string) => v.split(',').map((x) => x.trim()).filter(Boolean);
const joinList = (v?: string[]) => (v ?? []).join(', ');

function requirementRow(q: Definition['require'][number], i: number, readOnly: boolean): SafeHtml {
  // By presence, not content: choosing "one of" before typing values must stick.
  const kind = q.pattern !== undefined ? 'pattern' : q.oneOf !== undefined ? 'oneOf' : 'any';
  const dis = readOnly ? html`disabled` : '';
  return html`
    <tr data-req="${i}">
      <td><input type="text" class="mono" data-req-field="key" value="${q.key}" placeholder="e.g. kintsugi.tier" aria-label="Key" ${dis} /></td>
      <td>
        <select data-req-field="kind" aria-label="Value constraint for ${q.key || 'this key'}" ${dis}>
          <option value="any" ${kind === 'any' ? html`selected` : ''}>any value</option>
          <option value="oneOf" ${kind === 'oneOf' ? html`selected` : ''}>one of</option>
          <option value="pattern" ${kind === 'pattern' ? html`selected` : ''}>matches pattern</option>
        </select>
      </td>
      <td>
        <input type="text" class="mono" data-req-field="value" aria-label="Allowed values or pattern"
          value="${kind === 'oneOf' ? joinList(q.oneOf) : q.pattern ?? ''}"
          placeholder="${kind === 'oneOf' ? 'app, data, edge' : kind === 'pattern' ? '^v\\d+\\.\\d+\\.\\d+$' : ''}"
          ${kind === 'any' || readOnly ? html`disabled` : ''} />
      </td>
      <td>${readOnly ? '' : html`<button type="button" class="btn-ceramic btn-subtle btn-danger" data-req-remove="${i}" aria-label="Remove ${q.key || 'requirement'}">Remove</button>`}</td>
    </tr>
  `;
}

/** Reads the form into editor.def (the form is the source while editing). */
function readForm(): Definition {
  const form = $<HTMLFormElement>('policy-editor-view');
  const val = (name: string) => (form.querySelector<HTMLInputElement | HTMLSelectElement>(`[name="${name}"]`)?.value ?? '').trim();
  const require = [...form.querySelectorAll<HTMLTableRowElement>('tr[data-req]')].map((row) => {
    const get = (f: string) => row.querySelector<HTMLInputElement | HTMLSelectElement>(`[data-req-field="${f}"]`)!.value.trim();
    const q: Definition['require'][number] = { key: get('key') };
    if (get('kind') === 'oneOf') q.oneOf = list(get('value'));
    if (get('kind') === 'pattern') q.pattern = get('value');
    return q;
  });
  const matcher = (prefix: string): Definition['match'] => {
    const m: Definition['match'] = {};
    if (val(prefix + 'kinds')) m.kinds = list(val(prefix + 'kinds'));
    if (val(prefix + 'names')) m.names = list(val(prefix + 'names'));
    if (val(prefix + 'namespaces')) m.namespaces = list(val(prefix + 'namespaces'));
    return m;
  };
  const match = matcher('');
  const exclude = matcher('exclude-');
  return {
    id: editor?.entry ? editor.entry.id : val('id'),
    description: val('description'),
    scope: val('scope') as Scope,
    environment: val('environment'),
    severity: val('severity') as Definition['severity'],
    enabled: form.querySelector<HTMLInputElement>('[name="enabled"]')!.checked,
    match,
    exclude,
    require,
  };
}

/** Constraints chosen but left empty: the server would read them as "any value". */
function emptyConstraints(def: Definition): string[] {
  return def.require.flatMap((q) => {
    const name = q.key || 'a key';
    if (q.oneOf !== undefined && q.oneOf.length === 0) return [`${name}: list the allowed values, or choose "any value"`];
    if (q.pattern !== undefined && q.pattern === '') return [`${name}: enter a pattern, or choose "any value"`];
    return [];
  });
}

function showProblems(list: string[]): void {
  const el = $('policy-editor-problems');
  el.hidden = list.length === 0;
  el.replaceChildren(...list.map((p) => Object.assign(document.createElement('li'), { textContent: p })));
}

function setStatus(text: string): void {
  $('policy-editor-status').textContent = text;
}

/** Which buttons the current change state and role allow. */
function actions(e: PolicyEntry | undefined): SafeHtml {
  const c = e?.change;
  const b = (action: string, label: string, cls = 'btn-ceramic') => html`<button type="button" class="${cls}" data-action="${action}">${label}</button>`;
  const out: SafeHtml[] = [b('dry-run', '▶ Dry run', 'btn-ceramic btn-subtle')];
  if (!c) {
    if (canDraft()) out.push(b('save', e ? 'Start a change (draft)' : 'Create draft'));
    if (canDraft() && e?.rule) out.push(b('retire', 'Propose retiring this rule', 'btn-ceramic btn-subtle btn-danger'));
    return html`${out}`;
  }
  const mine = canEdit(c);
  if (c.status === 'draft' && mine) {
    if (c.action === 'upsert') out.push(b('save', 'Save draft', 'btn-ceramic btn-subtle'));
    if (e?.stale) out.push(b('rebase', 'Rebase on the repository version', 'btn-ceramic btn-subtle'));
    out.push(b('submit', 'Submit for review'));
  }
  if (c.status === 'in_review' && isAdmin()) {
    out.push(b('approve', 'Approve'));
    out.push(b('request-changes', 'Request changes', 'btn-ceramic btn-subtle'));
  }
  if (c.status === 'approved' && canDraft()) out.push(b('land', 'Open in VSCode ↗'));
  if (mine) out.push(b('withdraw', 'Withdraw change', 'btn-ceramic btn-subtle btn-danger'));
  return html`${out}`;
}

function changeBanner(e: PolicyEntry | undefined): SafeHtml {
  const c = e?.change;
  if (!c) {
    return e
      ? html`<p class="muted meta">Active in the repository: <code>${e.rule?.file ?? ''}</code> · revision <code>${e.rule?.revision ?? ''}</code>. Edits become a draft for review.</p>`
      : html`<p class="muted meta">A new rule is created as a draft; once approved it is written to <code>.kintsugi/policies/&lt;id&gt;.yaml</code>.</p>`;
  }
  const [label, tone] = STATE[e!.state];
  return html`
    <div class="policy-banner">
      ${pill(c.action === 'delete' ? `${label} · retire this rule` : label, tone)}
      <span class="muted meta">by ${c.createdBy}${c.reviewedBy ? ` · reviewed by ${c.reviewedBy}` : ''}</span>
      ${c.reviewNote ? html`<p class="notice-info">Review note: ${c.reviewNote}</p>` : ''}
      ${e!.stale ? html`<p class="notice">The rule changed in the repository since this draft was started. Compare, then <strong>Rebase</strong> before it can be approved.</p>` : ''}
      ${c.status === 'approved' ? html`<p class="notice-info">Approved. <strong>Open in VSCode</strong> writes ${c.action === 'delete' ? 'the deletion' : 'the file'} into your checkout; commit it and this change closes itself once the portal's checkout has it.</p>` : ''}
    </div>
  `;
}

function renderEditor(): void {
  if (!editor) return;
  const { entry, def } = editor;
  const c = entry?.change;
  // Editable: a new rule, an active rule (starts a change), or your own draft of an upsert.
  const editable = canDraft() && (!c || (c.status === 'draft' && c.action === 'upsert' && canEdit(c)));
  const dis = editable ? '' : html`disabled`;
  const scope = SCOPES.find((s) => s.value === def.scope) ?? SCOPES[0];
  const envs = knownEnvironments();
  setHtml(
    $('policy-editor-view'),
    html`
      <div class="section-heading">
        <span>${entry ? html`Rule <code>${entry.id}</code>` : 'New rule'}</span>
        <button type="button" class="btn-ceramic btn-subtle" data-action="back">← All rules</button>
      </div>
      ${changeBanner(entry)}
      <div class="policy-form">
        <label class="field">
          <span class="muted">Id (file name)</span>
          <input type="text" name="id" class="mono" value="${def.id}" maxlength="64" placeholder="e.g. k8s-team-label" ${entry ? html`disabled` : dis} />
        </label>
        <label class="field policy-wide">
          <span class="muted">Description</span>
          <input type="text" name="description" value="${def.description}" maxlength="200" ${dis} />
        </label>
        <label class="field">
          <span class="muted">Checks</span>
          <select name="scope" ${dis}>${SCOPES.map((s) => html`<option value="${s.value}" ${s.value === def.scope ? html`selected` : ''}>${s.label}</option>`)}</select>
        </label>
        <label class="field">
          <span class="muted">Environment</span>
          <select name="environment" ${dis}>
            <option value="all" ${def.environment === 'all' ? html`selected` : ''}>All environments</option>
            ${envs.map((e) => html`<option value="${e.slug}" ${e.slug === def.environment ? html`selected` : ''}>${e.name}</option>`)}
          </select>
        </label>
        <label class="field">
          <span class="muted">Severity</span>
          <select name="severity" ${dis}>
            ${(['info', 'warn', 'block'] as const).map((s) => html`<option value="${s}" ${s === def.severity ? html`selected` : ''}>${s === 'block' ? 'block (fails the scan)' : s}</option>`)}
          </select>
        </label>
        <label class="field policy-check">
          <input type="checkbox" name="enabled" ${def.enabled ? html`checked` : ''} ${dis} />
          <span>Enabled</span>
        </label>
      </div>

      <h4 class="policy-sub">Required keys</h4>
      <div class="table-wrap">
        <table class="env-table">
          <thead><tr><th>Key</th><th>Value</th><th>Allowed</th><th></th></tr></thead>
          <tbody>${def.require.map((q, i) => requirementRow(q, i, !editable))}</tbody>
        </table>
      </div>
      ${editable ? html`<button type="button" class="btn-ceramic btn-subtle" data-action="add-req">+ Require another key</button>` : ''}

      <h4 class="policy-sub">Only check… <span class="muted meta">(optional; comma-separated globs, every filled field must match)</span></h4>
      <div class="policy-form">
        <label class="field"><span class="muted">Kinds</span><input type="text" name="kinds" class="mono" value="${joinList(def.match?.kinds)}" placeholder="${scope.kinds}" ${dis} /></label>
        <label class="field"><span class="muted">Names</span><input type="text" name="names" class="mono" value="${joinList(def.match?.names)}" placeholder="api-*" ${dis} /></label>
        <label class="field"><span class="muted">Namespaces / Compose projects</span><input type="text" name="namespaces" class="mono" value="${joinList(def.match?.namespaces)}" placeholder="shop" ${dis} /></label>
      </div>

      <h4 class="policy-sub">…but skip <span class="muted meta">(optional; resources matching every filled field aren't checked)</span></h4>
      <div class="policy-form">
        <label class="field"><span class="muted">Kinds</span><input type="text" name="exclude-kinds" class="mono" value="${joinList(def.exclude?.kinds)}" placeholder="Kustomization, GitRepository" ${dis} /></label>
        <label class="field"><span class="muted">Names</span><input type="text" name="exclude-names" class="mono" value="${joinList(def.exclude?.names)}" placeholder="legacy-*" ${dis} /></label>
        <label class="field"><span class="muted">Namespaces / Compose projects</span><input type="text" name="exclude-namespaces" class="mono" value="${joinList(def.exclude?.namespaces)}" placeholder="flux-system" ${dis} /></label>
      </div>

      <ul class="problem-list" id="policy-editor-problems" hidden></ul>
      <div class="btn-row form-actions">${actions(entry)}<span class="muted meta" id="policy-editor-status" role="status"></span></div>
      <div id="policy-dry-run"></div>
    `
  );
}

function openEditor(id: string | null): void {
  const entry = id ? data?.rules.find((e) => e.id === id) : undefined;
  const source = entry?.change?.definition ?? entry?.rule;
  editor = { entry, def: source ? structuredClone({ ...source, match: source.match ?? {}, exclude: source.exclude ?? {}, require: source.require ?? [] }) : blankRule() };
  $('policy-list-view').hidden = true;
  $('policy-editor-view').hidden = false;
  renderEditor();
  $('policy-editor-view').scrollIntoView({ block: 'start' });
}

function closeEditor(): void {
  editor = null;
  $('policy-editor-view').hidden = true;
  $('policy-list-view').hidden = false;
}

function dryRunSide(title: string, side: DryRunSide): SafeHtml {
  const c = side.counts;
  return html`
    <div class="dry-side">
      <h5>${title}</h5>
      <div class="btn-row">${pill(`${c.pass ?? 0} pass`, 'ok')} ${pill(`${c.drift ?? 0} drift`, 'warn')} ${pill(`${c.violation ?? 0} violation${c.violation === 1 ? '' : 's'}`, 'fail')}</div>
    </div>
  `;
}

function renderDryRun(r: DryRun): void {
  const failing = r.proposed.findings;
  const name = (s: string) => html`<code class="break-all">${s}</code>`;
  setHtml(
    $('policy-dry-run'),
    html`
      <section class="detail-section dry-run">
        <h4>Dry run <span class="muted meta">against the scanned checkout and watched containers, as ${r.environment}; nothing recorded</span></h4>
        <div class="dry-sides">
          ${r.current ? dryRunSide('Repository version', r.current) : ''}
          ${dryRunSide(r.current ? 'With this change' : 'This rule', r.proposed)}
        </div>
        ${r.newlyFailing?.length ? html`<p><strong>Newly failing (${r.newlyFailing.length}):</strong> ${r.newlyFailing.map((n, i) => html`${i ? ', ' : ''}${name(n)}`)}</p>` : ''}
        ${r.fixed?.length ? html`<p><strong>No longer failing (${r.fixed.length}):</strong> ${r.fixed.map((n, i) => html`${i ? ', ' : ''}${name(n)}`)}</p>` : ''}
        ${failing.length
          ? html`<details ${failing.length <= 8 ? html`open` : ''}><summary>${failing.length} failing resource${failing.length === 1 ? '' : 's'}</summary>
              <ul class="dry-findings">${failing.map((f) => {
                const invalid = Array.isArray(f.details?.invalid) ? (f.details!.invalid as { key: string; value: string; expected: string }[]) : [];
                return html`<li>${pill(f.status, f.status === 'violation' ? 'fail' : 'warn')} ${name(f.resourceName)}
                  ${f.missingKeys.length ? html`<span class="muted meta">missing ${f.missingKeys.join(', ')}</span>` : ''}
                  ${invalid.map((v) => html`<span class="muted meta"> ${v.key}=${v.value} (expected ${v.expected})</span>`)}</li>`;
              })}</ul></details>`
          : Object.values(r.proposed.counts).some((n) => (n ?? 0) > 0)
            ? html`<p class="muted">Nothing fails this rule.</p>`
            : html`<p class="muted">Nothing in scope: no resource matched this rule. <span class="meta">${r.proposed.summary}</span></p>`}
        ${r.proposed.warnings.length ? html`<details><summary class="muted">${r.proposed.warnings.length} scan warning(s)</summary><ul>${r.proposed.warnings.map((w) => html`<li>${w}</li>`)}</ul></details>` : ''}
        <details><summary class="muted">YAML written to the repository</summary><pre class="policy-yaml">${r.yaml}</pre></details>
      </section>
    `
  );
}

async function act(action: string): Promise<void> {
  if (!editor) return;
  const e = editor.entry;
  const c = e?.change;
  showProblems([]);
  if (action === 'back') return closeEditor();
  if (action === 'add-req') {
    editor.def = readForm();
    editor.def.require.push({ key: '' });
    return renderEditor();
  }
  const fail = (res: { status: number; data: { error?: string; problems?: string[] } }) =>
    showProblems(res.data.problems?.length ? res.data.problems : [res.data.error ?? `Request failed (HTTP ${res.status})`]);
  const done = async (message: string, reopenId?: string) => {
    await load();
    if (reopenId && data?.rules.some((x) => x.id === reopenId)) openEditor(reopenId);
    else closeEditor();
    if (editor) setStatus(message);
  };

  if (['dry-run', 'save', 'submit'].includes(action)) {
    const empty = emptyConstraints(readForm());
    if (empty.length) return showProblems(empty);
  }
  if (action === 'dry-run') {
    setStatus('Running…');
    const res = await api<DryRun>('POST', '/api/v1/policies/dry-run', { definition: readForm() });
    setStatus('');
    if (!res.ok) return fail(res);
    return renderDryRun(res.data);
  }
  if (action === 'save') {
    const def = readForm();
    const res = c
      ? await api('PUT', `/api/v1/policy-changes/${c.id}`, { definition: def })
      : await api('POST', '/api/v1/policy-changes', { action: 'upsert', definition: def });
    if (!res.ok) return fail(res);
    return done('Draft saved.', def.id);
  }
  if (action === 'retire' && e) {
    const res = await api('POST', '/api/v1/policy-changes', { action: 'delete', ruleId: e.id });
    if (!res.ok) return fail(res);
    return done('Retirement drafted: submit it for review.', e.id);
  }
  if (!c) return;
  if (action === 'rebase') {
    const res = await api('PUT', `/api/v1/policy-changes/${c.id}`, { rebase: true });
    if (!res.ok) return fail(res);
    return done('Rebased on the repository version: check your edits still make sense.', c.ruleId);
  }
  if (action === 'land') {
    const res = await api<{ applyLink: string }>('POST', `/api/v1/policy-changes/${c.id}/land`);
    if (!res.ok) return fail(res);
    window.location.href = res.data.applyLink;
    return setStatus('Opened VSCode. Commit the change there; it closes itself once the portal’s checkout has it.');
  }
  let note = '';
  if (action === 'request-changes') {
    note = (await openTextModal({
      title: 'Request changes',
      description: `Send ${c.ruleId} back to ${c.createdBy} as a draft, with a note.`,
      label: 'What needs to change?',
      confirmLabel: 'Send back',
    }))?.trim() ?? '';
    if (!note) return;
  }
  if (action === 'submit' && c.action === 'upsert') {
    // Save pending edits first, so what is reviewed is what is on screen.
    const saved = await api('PUT', `/api/v1/policy-changes/${c.id}`, { definition: readForm() });
    if (!saved.ok) return fail(saved);
  }
  const res = await api('POST', `/api/v1/policy-changes/${c.id}/${action}`, note ? { note } : undefined);
  if (!res.ok) return fail(res);
  const messages: Record<string, string> = {
    submit: 'Submitted for review.',
    approve: 'Approved: open it in VSCode to write it into the repository.',
    'request-changes': 'Sent back to the author.',
    withdraw: 'Change withdrawn.',
  };
  return done(messages[action] ?? 'Done.', action === 'withdraw' ? undefined : c.ruleId);
}

export async function initPoliciesTab(operator: Operator): Promise<void> {
  me = operator;
  await fetchEnvironments(); // names and colours for environment tags and the picker
  $('policy-new').addEventListener('click', () => openEditor(null));
  $('policy-list-view').addEventListener('click', (ev) => {
    const id = (ev.target as Element).closest<HTMLElement>('[data-open]')?.dataset.open;
    if (id) openEditor(id);
  });
  const form = $<HTMLFormElement>('policy-editor-view');
  form.addEventListener('click', (ev) => {
    const target = ev.target as Element;
    const remove = target.closest<HTMLElement>('[data-req-remove]')?.dataset.reqRemove;
    if (remove !== undefined && editor) {
      editor.def = readForm();
      editor.def.require.splice(Number(remove), 1);
      return renderEditor();
    }
    const action = target.closest<HTMLElement>('[data-action]')?.dataset.action;
    if (action) void act(action);
  });
  // Switching a key's constraint type enables its value box; switching scope updates hints.
  form.addEventListener('change', (ev) => {
    const el = ev.target as HTMLElement;
    if (editor && (el.matches('[data-req-field="kind"]') || el.matches('[name="scope"]'))) {
      editor.def = readForm();
      renderEditor();
    }
  });
  await load();
}
