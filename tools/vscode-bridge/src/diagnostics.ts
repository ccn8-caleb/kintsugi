// Shows policy findings for open Kubernetes YAML and Terraform files as editor
// problems: checked by the portal against the repository's rules, on open and
// on save (not on every keystroke).
import * as path from 'node:path';
import * as vscode from 'vscode';
import { client, onDidChangeSession } from './auth';
import { checkable, toProblems, type Finding } from './findings';

interface CheckResult {
  environment: string;
  findings: Finding[];
  severity: Record<string, string>;
}

const SEVERITY = {
  error: vscode.DiagnosticSeverity.Error,
  warning: vscode.DiagnosticSeverity.Warning,
  info: vscode.DiagnosticSeverity.Information,
} as const;

let collection: vscode.DiagnosticCollection;

/** The file's path relative to its workspace folder, with forward slashes. */
function repoPath(doc: vscode.TextDocument): string | undefined {
  if (doc.uri.scheme !== 'file') return undefined;
  const folder = vscode.workspace.getWorkspaceFolder(doc.uri);
  if (!folder) return undefined;
  return path.relative(folder.uri.fsPath, doc.uri.fsPath).split(path.sep).join('/');
}

const enabled = () => vscode.workspace.getConfiguration('kintsugi').get<boolean>('checkPolicies', true);

export async function checkDocument(doc: vscode.TextDocument, explicit = false): Promise<void> {
  const rel = repoPath(doc);
  if (!rel || !checkable(rel) || (!explicit && !enabled())) return;
  const c = await client();
  if (!c) {
    if (explicit) throw new Error('Kintsugi: sign in first (Kintsugi: Sign in).');
    return;
  }
  let result: CheckResult;
  try {
    result = await c.post<CheckResult>('/api/v1/policies/check', { path: rel, content: doc.getText() });
  } catch (err) {
    if (explicit) throw err;
    return; // background checks stay quiet (portal down, token expired…)
  }
  const studio = vscode.Uri.parse(c.page('/settings#policies'));
  const diagnostics = toProblems(result.findings, result.severity).map((p) => {
    const line = Math.min(p.line, doc.lineCount - 1);
    const d = new vscode.Diagnostic(doc.lineAt(line).range, p.message, SEVERITY[p.severity]);
    d.source = `Kintsugi (${result.environment})`;
    d.code = { value: p.ruleId, target: studio };
    return d;
  });
  collection.set(doc.uri, diagnostics);
  if (explicit && diagnostics.length === 0) {
    void vscode.window.showInformationMessage(`Kintsugi: ${rel} passes every policy rule (${result.environment}).`);
  }
}

export function initDiagnostics(context: vscode.ExtensionContext): void {
  collection = vscode.languages.createDiagnosticCollection('kintsugi');
  const checkOpen = () => vscode.workspace.textDocuments.forEach((d) => void checkDocument(d));
  context.subscriptions.push(
    collection,
    vscode.workspace.onDidOpenTextDocument((d) => void checkDocument(d)),
    vscode.workspace.onDidSaveTextDocument((d) => void checkDocument(d)),
    vscode.workspace.onDidCloseTextDocument((d) => collection.delete(d.uri)),
    onDidChangeSession(() => {
      collection.clear();
      checkOpen();
    }),
    vscode.workspace.onDidChangeConfiguration((e) => {
      if (!e.affectsConfiguration('kintsugi.checkPolicies')) return;
      collection.clear();
      if (enabled()) checkOpen();
    }),
  );
  checkOpen();
}
