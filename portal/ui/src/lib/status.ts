// Status → pill colour mapping, shared by every page so the same state always
// looks the same.
import { html, type SafeHtml } from './html';
import type { FleetSnapshot, PolicyFinding } from './api';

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

export const containerTone = (state: string): Tone => (state === 'running' ? 'ok' : 'warn');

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
