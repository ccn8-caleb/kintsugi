// Sign-in with a personal access token, kept in VSCode's SecretStorage
// (the OS keychain), never in settings or files.
import * as vscode from 'vscode';
import { PortalClient, TOKEN_PATTERN, type Me } from './client';
import { portalBaseUrl } from './portal';

const SECRET_KEY = 'kintsugi.accessToken';

let secrets: vscode.SecretStorage;
const changed = new vscode.EventEmitter<void>();
/** Fires after signing in or out. */
export const onDidChangeSession = changed.event;

export function initAuth(context: vscode.ExtensionContext): void {
  secrets = context.secrets;
  context.subscriptions.push(changed, secrets.onDidChange((e) => e.key === SECRET_KEY && void refreshContext()));
  void refreshContext();
}

function baseUrl(): URL {
  return portalBaseUrl(vscode.workspace.getConfiguration('kintsugi').get<string>('portalUrl') ?? '');
}

async function refreshContext(): Promise<void> {
  const token = await secrets.get(SECRET_KEY);
  await vscode.commands.executeCommand('setContext', 'kintsugi.signedIn', Boolean(token));
  changed.fire();
}

/** A client for the signed-in user, or undefined when signed out. */
export async function client(): Promise<PortalClient | undefined> {
  const token = await secrets.get(SECRET_KEY);
  return token ? new PortalClient(baseUrl(), token) : undefined;
}

export async function signIn(): Promise<void> {
  const base = baseUrl();
  const token = await vscode.window.showInputBox({
    title: `Kintsugi: sign in to ${base.origin}`,
    prompt: 'Paste a personal access token (portal → Settings → Access tokens).',
    password: true,
    ignoreFocusOut: true,
    validateInput: (v) => (TOKEN_PATTERN.test(v.trim()) ? undefined : 'Access tokens look like kpat_ followed by 48 hex characters.'),
  });
  if (!token) return;
  // Check it before storing it.
  const me = await new PortalClient(base, token.trim()).get<Me>('/api/v1/me');
  await secrets.store(SECRET_KEY, token.trim());
  void vscode.window.showInformationMessage(`Kintsugi: signed in as ${me.email} (${me.role}).`);
}

export async function signOut(): Promise<void> {
  await secrets.delete(SECRET_KEY);
  void vscode.window.showInformationMessage('Kintsugi: signed out. Revoke the token in the portal if you no longer need it.');
}
