export interface Cluster {
  name: string;
  environment: string;
  k8sVersion: string;
  nodes: number;
  gitRevision: string;
  status: 'healthy' | 'sleeping';
  overlayPath: string;
  connectCommand: string;
  connectPrereq: string;
}

export interface PortMapping {
  ip?: string;
  privatePort: number;
  publicPort?: number;
  type: string;
}

export interface WatchedContainer {
  id: string;
  name: string;
  image: string;
  tier: string;
  /** created | running | paused | restarting | exited | dead */
  state: string;
  /** Docker's human-readable status, e.g. "Up 3 minutes (healthy)". */
  status: string;
  /** Healthcheck result; absent when the container has no healthcheck. */
  health?: 'healthy' | 'unhealthy' | 'starting';
  /** Set for exited containers. */
  exitCode?: number;
  composeProject?: string;
  /** Environment slug from Settings: kintsugi.env label, Compose mapping, or host default ("" = none). */
  environment: string;
  createdAt?: string;
  ports?: PortMapping[];
  labels?: Record<string, string>;
  logsCommand: string;
  inspectCommand?: string;
  statsCommand?: string;
  /** Latest resource sample; absent until the sampler has seen the container running. */
  stats?: ContainerStats;
}

export interface ContainerStats {
  /** 100 = one full CPU core, like `docker stats`. */
  cpuPercent: number;
  memoryBytes: number;
  memoryLimitBytes: number;
  netRxPerSec: number;
  netTxPerSec: number;
  diskReadPerSec: number;
  diskWritePerSec: number;
  pids: number;
  sampledAt: string;
  /** True on the first sample: CPU and rates need two samples. */
  partial: boolean;
}

export interface DaemonStatus {
  state: 'connected' | 'unreachable' | 'error' | 'unsupported';
  message: string;
}

export interface DockerWatchReport {
  daemon: DaemonStatus;
  totalScanned: number;
  containers: WatchedContainer[];
}

export interface PolicyFinding {
  id: string;
  runId: string;
  ruleId: string;
  environment: string;
  resourceKind: string;
  resourceName: string;
  status: 'pass' | 'drift' | 'violation';
  missingKeys: string[];
  details?: Record<string, unknown>;
  source: string;
  observedAt: string;
}

export interface FleetSnapshot {
  id: string;
  clusterName: string;
  environment: string;
  desiredRevision: string;
  observedRevision: string;
  k8sVersion: string;
  alignmentState: 'aligned' | 'drifted' | 'sleeping' | 'degraded';
  summary?: Record<string, unknown>;
  recordedAt: string;
}

export interface AuditEntry {
  id: string;
  actorEmail: string;
  action: string;
  target: string;
  environment: string;
  metadata?: Record<string, unknown>;
  createdAt: string;
}

export interface OverviewResponse {
  operator?: Operator;
  grafanaBaseUrl: string;
  clusters: Cluster[];
  auditLogs?: AuditEntry[];
  dockerWatch?: DockerWatchReport;
  compliance?: { counts: ComplianceCounts };
  /** Parts of the response that failed to load (e.g. "auditLogs"). */
  errors?: string[];
  fleetSnapshots?: FleetSnapshot[];
  /** Response fields that are placeholders, e.g. ["clusters"]. */
  sampleData?: string[];
}

export interface ComplianceCounts {
  passing: number;
  drifted: number;
  violations: number;
}

/** One scan (portal "Run Audit Scan" or kintsugi-audit upload). */
export interface AuditRun {
  id: string;
  source: string;
  environment: string;
  actor: string;
  command: string;
  exitCode: number;
  durationMs: number;
  summary: string;
  warnings: string[];
  repoRevision?: string;
  repoBranch?: string;
  repoDirty?: boolean;
  counts: ComplianceCounts;
  createdAt: string;
}

/** A rule from the repository (.kintsugi/policies/<id>.yaml). */
export interface PolicyRule {
  id: string;
  description: string;
  scope: 'terraform_tag' | 'k8s_label' | 'docker_label' | 'fleet_alignment';
  environment: string;
  severity: 'info' | 'warn' | 'block';
  enabled: boolean;
  match: { kinds?: string[]; names?: string[]; namespaces?: string[] };
  /** Skips resources that would otherwise match (every filled list must match). */
  exclude?: { kinds?: string[]; names?: string[]; namespaces?: string[] };
  require: { key: string; oneOf?: string[]; pattern?: string }[];
  revision?: string;
  file?: string;
}

/** A key whose value breaks a rule's constraint (finding details.invalid). */
export interface InvalidValue {
  key: string;
  value: string;
  expected: string;
}

/** Current compliance state: the latest run per source and environment. */
export interface AuditFindingsResponse {
  runs: AuditRun[];
  counts: ComplianceCounts;
  findings: PolicyFinding[];
  rules: PolicyRule[];
  /** Rule files that could not be loaded, and why. */
  ruleProblems: string[];
}

export interface AuditLogPage {
  entries: AuditEntry[];
  /** Cursor for the next (older) page, or null at the end. */
  next: string | null;
}

// ---- Pipelines (bh run reports) ---------------------------------------------------

export type PipelineOutcome = 'ok' | 'changes' | 'failed' | 'error';

/** One pipeline run: the records of a repository sharing a CI pipeline (or one local bh run). */
export interface PipelineRun {
  repository: string;
  runKey: string;
  started: string;
  /** First start to last finish. */
  wallMs: number;
  steps: number;
  failed: number;
  changes: number;
  outcome: 'ok' | 'changes' | 'failed';
  slowest: string;
  slowestMs: number;
  platform: string;
  pipeline: string;
  ref: string;
  commit: string;
  url: string;
}

export interface PipelineRunsPage {
  runs: PipelineRun[];
  repositories: string[];
  /** Cursor for older runs, or null at the end. */
  next: string | null;
}

/** One command a bh step ran. */
export interface PipelineRecord {
  name: string;
  runId: string;
  command: string[];
  omittedArgs: number;
  dir: string;
  started: string;
  durationMs: number;
  exitCode: number;
  outcome: PipelineOutcome;
  signal: string;
  error: string;
  summary: Record<string, number>;
  bhVersion: string;
  job: string;
}

export interface PipelineRunDetail {
  run: PipelineRun;
  records: PipelineRecord[];
}

export interface PipelineStepStat {
  name: string;
  runs: number;
  failed: number;
  medianMs: number;
  p90Ms: number;
  /** Per run, oldest first. */
  durations: number[];
}

export interface PipelineStepsResponse {
  repository: string;
  runs: number;
  steps: PipelineStepStat[];
}

export function fetchPipelineRuns(opts: {
  repository?: string;
  failedOnly?: boolean;
  before?: string | null;
}): Promise<PipelineRunsPage | null> {
  const params = new URLSearchParams();
  if (opts.repository) params.set('repository', opts.repository);
  if (opts.failedOnly) params.set('outcome', 'failed');
  if (opts.before) params.set('before', opts.before);
  return getJSON<PipelineRunsPage>(`/api/v1/pipelines?${params}`);
}

export function fetchPipelineRun(repository: string, runKey: string): Promise<PipelineRunDetail | null> {
  return getJSON<PipelineRunDetail>(`/api/v1/pipelines/run?${new URLSearchParams({ repository, key: runKey })}`);
}

export function fetchPipelineSteps(repository: string): Promise<PipelineStepsResponse | null> {
  return getJSON<PipelineStepsResponse>(`/api/v1/pipelines/steps?${new URLSearchParams({ repository })}`);
}

export interface Operator {
  email: string;
  role: 'viewer' | 'operator' | 'admin';
  twoFaEnforced: boolean;
  hasTotp: boolean;
}

async function getJSON<T>(url: string): Promise<T | null> {
  const res = await fetch(url);
  if (res.status === 401) {
    window.location.href = '/login';
    return null;
  }
  if (!res.ok) throw new Error(`GET ${url} failed: HTTP ${res.status}`);
  return (await res.json()) as T;
}

/** The signed-in user (used by the page shell for the header). */
export function fetchMe(): Promise<Operator | null> {
  return getJSON<Operator>('/api/v1/me');
}

let overviewRequest: Promise<OverviewResponse | null> | null = null;

/**
 * Dashboard data. Cached per page load so the page script and the shell's
 * mobile dock share one request; pass refresh=true after a change.
 */
export function fetchOverview(refresh = false): Promise<OverviewResponse | null> {
  if (refresh || !overviewRequest) {
    overviewRequest = getJSON<OverviewResponse>('/api/v1/overview').then((data) => {
      if (data) markSampleData(data.sampleData ?? []);
      return data;
    });
  }
  return overviewRequest;
}

/**
 * Shows each <SampleBadge field="x"> whose field (or a sub-field like "x.y")
 * the server reports as placeholder data.
 */
function markSampleData(fields: string[]): void {
  document.querySelectorAll<HTMLElement>('[data-sample]').forEach((badge) => {
    const key = badge.dataset.sample ?? '';
    badge.hidden = !fields.some((f) => f === key || f.startsWith(`${key}.`));
  });
}

export function fetchAuditFindings(): Promise<AuditFindingsResponse | null> {
  return getJSON<AuditFindingsResponse>('/api/v1/audit/findings');
}

/** One page of the audit log; env "all" means every environment. */
export function fetchAuditLog(env: string, before?: string | null, limit = 50): Promise<AuditLogPage | null> {
  const params = new URLSearchParams({ limit: String(limit) });
  if (env !== 'all') params.set('env', env);
  if (before) params.set('before', before);
  return getJSON<AuditLogPage>(`/api/v1/audit/log?${params}`);
}

/** grafanaContainerLink opens the container dashboard filtered to one container. */
export function grafanaContainerLink(dashboardUrl: string, containerName: string): string {
  return `${dashboardUrl}?${new URLSearchParams({ 'var-container': containerName })}`;
}

/** The environment chosen in the header filter ("all" or an environment slug). */
export function getSelectedEnv(): string {
  return (document.getElementById('env-filter') as HTMLSelectElement | null)?.value ?? 'all';
}

/** True if item belongs to env; items tagged "all" match every env when includeAll is set. */
export function matchesEnv(item: { environment: string }, env: string, includeAll = false): boolean {
  return env === 'all' || item.environment === env || (includeAll && item.environment === 'all');
}

/**
 * Calls render when anything that affects how data is displayed changes: the
 * environment filter, or the local repo path / host OS used for VSCode links.
 */
export function onViewChange(render: () => void): void {
  document.getElementById('env-filter')?.addEventListener('change', render);
  window.addEventListener('kintsugi:repo-settings-changed', render);
}

/** formatBytes renders a byte count with binary units (1.5 GiB). */
export function formatBytes(n: number): string {
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  let v = Math.max(0, n);
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${i === 0 || v >= 10 ? Math.round(v) : v.toFixed(1)} ${units[i]}`;
}

// ---- GitHub repositories (decision 006) ----------------------------------------------

export interface GitHubBranch {
  name: string;
  headSha: string;
  /** Against the default branch; null until compared. */
  ahead: number | null;
  behind: number | null;
  protected: boolean;
}

/** '' when no run or status was seen. */
export type GitHubCIState = '' | 'pending' | 'success' | 'failure';

export interface GitHubRepository {
  fullName: string;
  htmlUrl: string;
  defaultBranch: string;
  private: boolean;
  archived: boolean;
  latestRelease: string;
  latestTag: string;
  /** Commits on development that master doesn't have; null without both branches. */
  unreleasedCommits: number | null;
  syncedAt: string | null;
  syncError: string;
  source: string;
  openPullRequests: number;
  failingPullRequests: number;
  branches: number;
  branchesWithoutPullRequest: GitHubBranch[];
  defaultBranchCi: GitHubCIState;
}

export interface GitHubPullRequest {
  repository: string;
  number: number;
  title: string;
  author: string;
  headRef: string;
  headSha: string;
  headRepository: string;
  baseRef: string;
  draft: boolean;
  state: 'open' | 'closed' | 'merged';
  htmlUrl: string;
  createdAt: string;
  updatedAt: string;
  closedAt: string | null;
  mergedAt: string | null;
  reviewState: '' | 'approved' | 'changes_requested' | 'commented';
  ciState: GitHubCIState;
}

export interface GitHubJob {
  name: string;
  status: string;
  conclusion: string;
  startedAt?: string | null;
  completedAt?: string | null;
}

export interface GitHubRun {
  id: number;
  workflow: string;
  event: string;
  headSha: string;
  headBranch: string;
  fromFork: boolean;
  status: string;
  conclusion: string;
  htmlUrl: string;
  startedAt: string | null;
  updatedAt: string;
  jobs: GitHubJob[];
  runNumber: number;
  /** The Pipelines run imported from its bh-report artifacts; '' when none was. */
  pipelineRunKey: string;
}

export interface GitHubSyncResult {
  startedAt: string;
  trigger: 'schedule' | 'request';
  durationMs: number;
  requests: number;
  error: string;
  rateRemaining: number | null;
}

export interface GitHubRepositoryDetail {
  repository: GitHubRepository;
  branches: GitHubBranch[];
  pullRequests: GitHubPullRequest[];
  runs: GitHubRun[];
  syncs: GitHubSyncResult[];
}

export interface GitHubRepositoriesResponse {
  /** False when no GITHUB_SOURCES_FILE is set: message says how to turn it on. */
  enabled: boolean;
  /** Minutes between scheduled syncs; 0 = off. */
  syncIntervalMinutes: number;
  repositories: GitHubRepository[];
  message?: string;
}

export function fetchGitHubRepositories(): Promise<GitHubRepositoriesResponse | null> {
  return getJSON('/api/v1/github/repositories');
}

/** Open pull requests across repositories (the server caps limit at 500). */
export function fetchOpenPullRequests(): Promise<{ pullRequests: GitHubPullRequest[] } | null> {
  return getJSON(`/api/v1/github/pull-requests?${new URLSearchParams({ limit: '500', state: 'open' })}`);
}

export function fetchGitHubRepository(fullName: string): Promise<GitHubRepositoryDetail | null> {
  const [owner, repo] = fullName.split('/');
  return getJSON(`/api/v1/github/repositories/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}`);
}
