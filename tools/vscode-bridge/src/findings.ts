// Turns portal policy findings into editor problems (vscode-free, unit-tested).

export interface Finding {
  ruleId: string;
  resourceName: string;
  status: 'pass' | 'drift' | 'violation';
  missingKeys: string[];
  details?: {
    line?: number;
    reason?: string;
    invalid?: { key: string; value: string; expected: string }[];
    unverifiable?: string[];
  };
}

export interface Problem {
  /** 0-based, for vscode.Range. */
  line: number;
  severity: 'error' | 'warning' | 'info';
  message: string;
  ruleId: string;
}

export function toProblems(findings: Finding[], ruleSeverity: Record<string, string>): Problem[] {
  return findings
    .filter((f) => f.status !== 'pass')
    .map((f) => {
      const parts: string[] = [];
      if (f.missingKeys.length) parts.push(`missing ${f.missingKeys.join(', ')}`);
      for (const v of f.details?.invalid ?? []) parts.push(`${v.key}=${v.value} (expected ${v.expected})`);
      if (f.details?.unverifiable?.length) parts.push(`can't verify ${f.details.unverifiable.join(', ')} statically`);
      if (f.details?.reason) parts.push(f.details.reason);
      const resource = f.resourceName.includes('#') ? f.resourceName.slice(f.resourceName.indexOf('#') + 1) : f.resourceName;
      const severity: Problem['severity'] = f.status === 'violation' ? 'error' : ruleSeverity[f.ruleId] === 'info' ? 'info' : 'warning';
      return {
        line: Math.max(0, (f.details?.line ?? 1) - 1),
        severity,
        message: `${resource}: ${parts.join('; ') || 'fails this rule'}`,
        ruleId: f.ruleId,
      };
    });
}

/** Files the portal can check: Kubernetes YAML and Terraform, not rule files. */
export function checkable(relPath: string): boolean {
  if (relPath.startsWith('.kintsugi/policies/')) return false;
  return /\.(ya?ml|tf)$/.test(relPath);
}
