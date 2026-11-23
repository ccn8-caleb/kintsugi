import { describe, expect, it } from 'vitest';
import { formatPorts, matchesEnv } from './api';

describe('matchesEnv', () => {
  it('matches everything for "all"', () => {
    expect(matchesEnv({ environment: 'production' }, 'all')).toBe(true);
  });

  it('matches only the selected environment', () => {
    expect(matchesEnv({ environment: 'production' }, 'production')).toBe(true);
    expect(matchesEnv({ environment: 'staging' }, 'production')).toBe(false);
  });

  it('includes items tagged "all" only when asked', () => {
    expect(matchesEnv({ environment: 'all' }, 'production')).toBe(false);
    expect(matchesEnv({ environment: 'all' }, 'production', true)).toBe(true);
  });
});

describe('formatPorts', () => {
  it('describes missing ports', () => {
    expect(formatPorts(undefined)).toBe('no exposed ports');
    expect(formatPorts([])).toBe('no exposed ports');
  });

  it('formats published and internal ports', () => {
    expect(
      formatPorts([
        { ip: '0.0.0.0', publicPort: 5432, privatePort: 5432, type: 'tcp' },
        { privatePort: 9000, type: 'tcp' },
      ])
    ).toBe('0.0.0.0:5432→5432/tcp, 9000/tcp');
  });
});
