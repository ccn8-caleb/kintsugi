// Status → pill colour mapping, shared by every page so the same state always
// looks the same.
import { html, type SafeHtml } from './html';
import type { DaemonStatus, FleetSnapshot, PolicyFinding, WatchedContainer } from './api';

export type Tone = 'ok' | 'warn' | 'fail' | 'neutral';

const TONE_CLASS: Record<Tone, string> = {
  ok: 'pill-ok',
  warn: 'pill-sleep',
  fail: 'pill-fail',
  neutral: '',
};

export function pill(label: string, tone: Tone): SafeHtml {
  return html`<span class="pill ${TONE_CLASS[tone]}">${label}</span>`;
}

export const clusterTone = (status: string): Tone => (status === 'healthy' ? 'ok' : 'warn');

/** A running container is only "ok" if its healthcheck (if any) passes; exit code 0 is a clean stop. */
export function containerTone(c: Pick<WatchedContainer, 'state' | 'health' | 'exitCode'>): Tone {
  if (c.state === 'running') {
    if (c.health === 'unhealthy') return 'fail';
    if (c.health === 'starting') return 'warn';
    return 'ok';
  }
  if (c.state === 'exited') return c.exitCode === 0 ? 'neutral' : 'fail';
  if (c.state === 'dead') return 'fail';
  return 'warn'; // created, paused, restarting
}

/** Short label for a container's condition, e.g. "running · unhealthy" or "exited (137)". */
export function containerLabel(c: Pick<WatchedContainer, 'state' | 'health' | 'exitCode'>): string {
  if (c.state === 'exited' && c.exitCode !== undefined) return `exited (${c.exitCode})`;
  return c.health ? `${c.state} · ${c.health}` : c.state;
}

/** One-word condition for tight spaces (Overview tiles): the health result if any, else the state. */
export function containerShortLabel(c: Pick<WatchedContainer, 'state' | 'health' | 'exitCode'>): string {
  if (c.state === 'exited' && c.exitCode !== undefined) return `exited (${c.exitCode})`;
  if (c.state === 'running' && c.health) return c.health;
  return c.state;
}

export const daemonTone = (d: Pick<DaemonStatus, 'state'> | { state: string }): Tone => (d.state === 'connected' ? 'ok' : 'fail');

/** Badge text for the Docker daemon, e.g. "3 watched of 12" or "unreachable". */
export function daemonLabel(r: { daemon: DaemonStatus; totalScanned: number; containers: unknown[] }): string {
  return r.daemon.state === 'connected' ? `${r.containers.length} watched of ${r.totalScanned}` : `Docker ${r.daemon.state}`;
}

export function findingTone(status: PolicyFinding['status']): Tone {
  if (status === 'pass') return 'ok';
  if (status === 'drift') return 'warn';
  return 'fail';
}

export function alignmentTone(s: FleetSnapshot): Tone {
  if (s.alignmentState === 'aligned' && s.desiredRevision === s.observedRevision) return 'ok';
  if (s.alignmentState === 'sleeping') return 'warn';
  return 'fail';
}

/** Audit actions ending in .passed / .failed (e.g. cli.run.failed) get a colour. */
export function auditActionTone(action: string): Tone {
  if (action.endsWith('.failed')) return 'fail';
  if (action.endsWith('.passed')) return 'ok';
  return 'neutral';
}

const TONE_RANK: Record<Tone, number> = { fail: 0, warn: 1, neutral: 2, ok: 3 };

/** Containers needing attention first (failing, then warning, then stopped), otherwise in their given order. */
export function byContainerUrgency<T extends Pick<WatchedContainer, 'state' | 'health' | 'exitCode'>>(containers: readonly T[]): T[] {
  return [...containers].sort((a, b) => TONE_RANK[containerTone(a)] - TONE_RANK[containerTone(b)]);
}

/** Overview panel: above this many watched containers, show a summary instead of one icon each. */
export const CONTAINER_ICON_LIMIT = 20;

/**
 * One-line fleet summary, e.g. "18 running · 1 unhealthy · 2 stopped". Unhealthy containers
 * are also counted as running; zero counts are left out.
 */
export function containerSummary(containers: Pick<WatchedContainer, 'state' | 'health'>[]): string {
  let running = 0, unhealthy = 0, stopped = 0, other = 0;
  for (const c of containers) {
    if (c.state === 'running') {
      running++;
      if (c.health === 'unhealthy') unhealthy++;
    } else if (c.state === 'exited' || c.state === 'dead') stopped++;
    else other++;
  }
  const parts: [number, string][] = [[running, 'running'], [unhealthy, 'unhealthy'], [stopped, 'stopped'], [other, 'other']];
  return parts.filter(([n]) => n > 0).map(([n, label]) => `${n} ${label}`).join(' · ') || 'none';
}
