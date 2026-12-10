// Formatting for the Pipelines page (bh run reports).
import type { PipelineOutcome, PipelineRecord } from './api';
import { pill, type Tone } from './status';
import type { SafeHtml } from './html';

/** 0.4s, 12.3s, 4m 05s, 1h 02m: the same as the server's overview card. */
export function formatStepDuration(ms: number): string {
  const s = Math.max(0, ms) / 1000;
  if (s < 60) return `${s.toFixed(1)}s`;
  if (s < 3600) return `${Math.floor(s / 60)}m ${String(Math.floor(s % 60)).padStart(2, '0')}s`;
  return `${Math.floor(s / 3600)}h ${String(Math.floor((s % 3600) / 60)).padStart(2, '0')}m`;
}

const OUTCOME_TONE: Record<PipelineOutcome, Tone> = {
  ok: 'ok',
  changes: 'warn',
  failed: 'fail',
  error: 'fail',
};

export function outcomePill(outcome: PipelineOutcome): SafeHtml {
  return pill(outcome, OUTCOME_TONE[outcome] ?? 'neutral');
}

// bh's summaries: terraform test (passed, failed, skipped), plan (to add,
// change, destroy) and apply/destroy (added, changed, destroyed). Known keys
// come in the tool's own order, others after them.
const SUMMARY_ORDER = ['passed', 'failed', 'skipped', 'add', 'change', 'destroy', 'added', 'changed', 'destroyed'];

/** "3 passed, 0 failed, 1 skipped", or "" with no summary. */
export function formatSummary(summary: Record<string, number> | null | undefined): string {
  if (!summary) return '';
  const keys = Object.keys(summary).sort((a, b) => {
    const ia = SUMMARY_ORDER.indexOf(a);
    const ib = SUMMARY_ORDER.indexOf(b);
    return (ia < 0 ? 99 : ia) - (ib < 0 ? 99 : ib) || a.localeCompare(b);
  });
  return keys.map((k) => `${summary[k]} ${k.replace(/_/g, ' ')}`).join(', ');
}

/** The command as bh recorded it, noting the arguments it left out. */
export function formatCommand(r: Pick<PipelineRecord, 'command' | 'omittedArgs'>): string {
  const words = r.command.join(' ');
  if (!r.omittedArgs) return words;
  return `${words} (+${r.omittedArgs} not recorded)`;
}

/** "ci:github:42" → "github #42"; "run:af40…" → "local run". */
export function runLabel(runKey: string): string {
  const ci = /^ci:([^:]+):(.+)$/.exec(runKey);
  return ci ? `${ci[1]} #${ci[2]}` : 'local run';
}

export interface RecordGroup {
  name: string;
  runId: string;
  records: PipelineRecord[];
}

/**
 * Groups a run's records by bh run (run id and name), keeping their order:
 * an --each run's directories end up in one group.
 */
export function groupRecords(records: PipelineRecord[]): RecordGroup[] {
  const groups: RecordGroup[] = [];
  const byKey = new Map<string, RecordGroup>();
  for (const r of records) {
    const key = `${r.runId}\u0000${r.name}`;
    let g = byKey.get(key);
    if (!g) {
      g = { name: r.name, runId: r.runId, records: [] };
      byKey.set(key, g);
      groups.push(g);
    }
    g.records.push(r);
  }
  return groups;
}
