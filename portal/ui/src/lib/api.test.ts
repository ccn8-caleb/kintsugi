import { describe, expect, it } from 'vitest';
import { formatBytes, grafanaContainerLink, matchesEnv } from './api';
import { formatWorkloadPorts } from './workloads';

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

describe('formatWorkloadPorts', () => {
  it('describes missing ports', () => {
    expect(formatWorkloadPorts([])).toBe('no exposed ports');
  });

  it('formats published and internal ports', () => {
    expect(
      formatWorkloadPorts([
        { hostIp: '0.0.0.0', hostPort: 5432, port: 5432, protocol: 'tcp' },
        { port: 9000, protocol: 'tcp' },
      ])
    ).toBe('0.0.0.0:5432→5432/tcp, 9000/tcp');
  });
});

describe('formatBytes', () => {
  it('uses binary units with one decimal below 10', () => {
    expect(formatBytes(0)).toBe('0 B');
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(1536)).toBe('1.5 KiB');
    expect(formatBytes(20 * 1024 * 1024)).toBe('20 MiB');
    expect(formatBytes(3.25 * 1024 ** 3)).toBe('3.3 GiB');
  });
});

describe('grafanaContainerLink', () => {
  it('filters the dashboard to one container, URL-encoded', () => {
    expect(grafanaContainerLink('http://localhost:3300/d/kintsugi-containers', 'authentik-server-1')).toBe(
      'http://localhost:3300/d/kintsugi-containers?var-container=authentik-server-1'
    );
    expect(grafanaContainerLink('https://g.example/d/x', 'a b&c')).toBe('https://g.example/d/x?var-container=a+b%26c');
  });
});
