import * as vscode from 'vscode';
import { GENERATED_SCHEME, generatedContent, handleApplyUri } from './apply';
import { initAuth, signIn, signOut } from './auth';
import { insertBlock } from './insert';
import { checkDocument, initDiagnostics } from './diagnostics';
import { proposeRetire, proposeRuleChange } from './propose';
import { CatalogTree } from './tree';

// Links the Kintsugi portal opens (any web page can open vscode:// links, so
// every action asks before doing anything):
//   vscode://concatn8.kintsugi-bridge/terminal?cmd=…                 run a CLI command
//   vscode://concatn8.kintsugi-bridge/apply?generation=…&token=…     write template files / policy changes
// Plus a Kintsugi sidebar (templates, blocks, policy rules) for users signed in
// with a personal access token.
export function activate(context: vscode.ExtensionContext) {
  initAuth(context);
  initDiagnostics(context);
  const tree = new CatalogTree(context);
  const guarded = (fn: (...args: any[]) => Promise<void>) => async (...args: any[]) => {
    try {
      await fn(...args);
    } catch (err) {
      void vscode.window.showErrorMessage((err as Error).message);
    }
  };
  context.subscriptions.push(
    vscode.window.registerTreeDataProvider('kintsugi.catalog', tree),
    vscode.commands.registerCommand('kintsugi.signIn', guarded(signIn)),
    vscode.commands.registerCommand('kintsugi.signOut', guarded(signOut)),
    vscode.commands.registerCommand('kintsugi.refresh', () => tree.refresh()),
    vscode.commands.registerCommand('kintsugi.openInPortal', (url: string) => vscode.env.openExternal(vscode.Uri.parse(url))),
    vscode.commands.registerCommand('kintsugi.openPolicyFile', guarded(openPolicyFile)),
    vscode.commands.registerCommand('kintsugi.insertBlock', guarded(insertBlock)),
    vscode.commands.registerCommand('kintsugi.proposeRuleChange', guarded(proposeRuleChange)),
    vscode.commands.registerCommand('kintsugi.proposeRetire', guarded(async (n) => {
      await proposeRetire(n);
      tree.refresh();
    })),
    vscode.commands.registerCommand('kintsugi.checkFile', guarded(async () => {
      const doc = vscode.window.activeTextEditor?.document;
      if (doc) await checkDocument(doc, true);
    })),
    vscode.workspace.registerTextDocumentContentProvider(GENERATED_SCHEME, generatedContent),
    vscode.window.registerUriHandler({
      async handleUri(uri: vscode.Uri) {
        switch (uri.path) {
          case '/terminal':
            return runInTerminal(uri);
          case '/apply':
            return handleApplyUri(uri);
        }
      },
    }),
  );
}

async function runInTerminal(uri: vscode.Uri): Promise<void> {
  const cmd = new URLSearchParams(uri.query).get('cmd');
  if (!cmd) return;

  // Modal confirmation ensures no webpage can silently execute shell commands
  const choice = await vscode.window.showInformationMessage(
    `Run Kintsugi command in VSCode terminal?\n\n${cmd}`,
    { modal: true },
    'Run',
  );
  if (choice !== 'Run') return;

  const terminal = vscode.window.activeTerminal ?? vscode.window.createTerminal('Kintsugi');
  terminal.show();
  terminal.sendText(cmd);
}

/** Opens a rule file (repository-relative path) from the first workspace folder that has it. */
async function openPolicyFile(rel: string): Promise<void> {
  for (const folder of vscode.workspace.workspaceFolders ?? []) {
    const uri = vscode.Uri.joinPath(folder.uri, ...rel.split('/'));
    try {
      await vscode.workspace.fs.stat(uri);
      await vscode.window.showTextDocument(uri);
      return;
    } catch {
      // not in this folder
    }
  }
  void vscode.window.showWarningMessage(`Kintsugi: ${rel} is not in an open workspace folder. Open your repository to edit rules.`);
}

export function deactivate() {}
