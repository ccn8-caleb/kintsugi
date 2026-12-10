import { describe, expect, it } from 'vitest';
import type { PipelineRecord } from './api';
import { formatCommand, formatStepDuration, formatSummary, groupRecords, outcomePill, runLabel } from './pipelines';

const rec = (over: Partial<PipelineRecord>): PipelineRecord => ({
  name: 'terraform test',
  runId: 'r1',
  command: ['terraform', 'test'],
  omittedArgs: 0,
  dir: '.',
  started: '2026-12-10T04:00:00Z',
  durationMs: 1000,
  exitCode: 0,
  outcome: 'ok',
  signal: '',
  error: '',
  summary: {},
  bhVersion: '0.1.19',
  job: 'check',
  ...over,
});

describe('pipelines formatting', () => {
  it('formats durations like the overview card', () => {
    expect([400, 12_345, 245_000, 3_720_000].map(formatStepDuration)).toEqual(['0.4s', '12.3s', '4m 05s', '1h 02m']);
  });

  it('orders a tool summary the way the tool prints it', () => {
    expect(formatSummary({ skipped: 1, failed: 0, passed: 3 })).toBe('3 passed, 0 failed, 1 skipped');
    expect(formatSummary({ destroy: 0, add: 1, change: 2 })).toBe('1 add, 2 change, 0 destroy');
    expect(formatSummary({})).toBe('');
    expect(formatSummary(undefined)).toBe('');
  });

  it('notes the arguments bh left out', () => {
    expect(formatCommand(rec({ command: ['terraform', 'plan', '-var'], omittedArgs: 1 }))).toBe('terraform plan -var (+1 not recorded)');
    expect(formatCommand(rec({}))).toBe('terraform test');
  });

  it('labels runs', () => {
    expect(runLabel('ci:github:42')).toBe('github #42');
    expect(runLabel('ci:gitlab:1234')).toBe('gitlab #1234');
    expect(runLabel('run:af407044')).toBe('local run');
  });

  it('colours outcomes', () => {
    expect(outcomePill('ok').value).toContain('pill-ok');
    expect(outcomePill('changes').value).toContain('pill-sleep');
    expect(outcomePill('error').value).toContain('pill-fail');
  });

  it('groups an --each run under one heading, in order', () => {
    const groups = groupRecords([
      rec({ runId: 'a', name: 'fmt' }),
      rec({ runId: 'b', dir: 'mods/a' }),
      rec({ runId: 'b', dir: 'mods/b', outcome: 'failed' }),
      rec({ runId: 'c', name: 'deploy' }),
    ]);
    expect(groups.map((g) => [g.name, g.records.length])).toEqual([
      ['fmt', 1],
      ['terraform test', 2],
      ['deploy', 1],
    ]);
  });
});
