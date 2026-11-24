// Policy changes from VSCode: propose an edited .kintsugi/policies file for
// review (a portal draft, or an update to your open draft), or propose
// retiring a rule from the sidebar. Review and landing stay in the portal.
import * as path from 'node:path';
import * as vscode from 'vscode';
import { client } from './auth';
import type { Me, PortalClient } from './client';

interface Entry {
  id: string;
  change?: { id: string; status: string; action: string; createdBy: string };
}

const RULE_PATH = /^\.kintsugi\/policies\/[a-z0-9][a-z0-9-]*\.ya?ml$/;

async function signedIn(): Promise<PortalClient> {
  const c = await client();
  if (!c) throw new Error('Kintsugi: sign in first (Kintsugi: Sign in).');
  return c;
}

async function openChange(c: PortalClient, ruleId: string): Promise<Entry['change'] | undefined> {
  const { rules } = await c.get<{ rules: Entry[] }>('/api/v1/policies');
  return rules.find((e) => e.id === ruleId)?.change;
}

async function offerSubmit(c: PortalClient, changeId: string, ruleId: string, verb: string): Promise<void> {
  const choice = await vscode.window.showInformationMessage(
    `Kintsugi: ${verb} a draft for ${ruleId}. Submit it for review now?`,
    'Submit for review',
    'Open Policy Studio',
  );
  if (choice === 'Submit for review') {
    await c.post(`/api/v1/policy-changes/${changeId}/submit`);
    void vscode.window.showInformationMessage(`Kintsugi: ${ruleId} is waiting for an admin's review.`);
  } else if (choice === 'Open Policy Studio') {
    await vscode.env.openExternal(vscode.Uri.parse(c.page('/settings#policies')));
  }
}

/** "Kintsugi: Propose this rule change for review" on an open rule file. */
export async function proposeRuleChange(): Promise<void> {
  const doc = vscode.window.activeTextEditor?.document;
  const folder = doc && vscode.workspace.getWorkspaceFolder(doc.uri);
  const rel = doc && folder ? path.relative(folder.uri.fsPath, doc.uri.fsPath).split(path.sep).join('/') : '';
  if (!doc || !RULE_PATH.test(rel)) throw new Error('Kintsugi: open a rule file (.kintsugi/policies/<id>.yaml) first.');
  const c = await signedIn();
  const ruleId = path.basename(rel).replace(/\.ya?ml$/, '');
  const body = { action: 'upsert', path: rel, yaml: doc.getText() };

  const existing = await openChange(c, ruleId);
  if (existing) {
    const me = await c.get<Me>('/api/v1/me');
    const mine = existing.createdBy.toLowerCase() === me.email.toLowerCase();
    if (existing.status !== 'draft' || existing.action !== 'upsert' || (!mine && me.role !== 'admin')) {
      throw new Error(`Kintsugi: ${ruleId} already has a change ${existing.status.replace('_', ' ')} by ${existing.createdBy}; continue it in the Policy Studio.`);
    }
  }
  const change = existing
    ? await c.request<{ id: string }>('PUT', `/api/v1/policy-changes/${existing.id}`, body)
    : await c.post<{ id: string }>('/api/v1/policy-changes', body);
  await offerSubmit(c, change.id, ruleId, existing ? 'Updated' : 'Created');
}

/** Sidebar: propose retiring a rule that is in the repository. */
export async function proposeRetire(node?: { data?: { id?: string } }): Promise<void> {
  const ruleId = node?.data?.id;
  if (!ruleId) return;
  const ok = await vscode.window.showWarningMessage(
    `Propose retiring ${ruleId}?`,
    { modal: true, detail: 'This drafts a change that deletes its rule file once approved and landed. Nothing changes until then.' },
    'Propose retiring',
  );
  if (ok !== 'Propose retiring') return;
  const c = await signedIn();
  const change = await c.post<{ id: string }>('/api/v1/policy-changes', { action: 'delete', ruleId });
  await offerSubmit(c, change.id, ruleId, 'Created');
}
