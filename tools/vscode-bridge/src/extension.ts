import * as vscode from 'vscode';
import { GENERATED_SCHEME, generatedContent, handleApplyUri } from './apply';

// Links the Kintsugi portal opens (any web page can open vscode:// links, so
// every action asks before doing anything):
//   vscode://concatn8.kintsugi-bridge/terminal?cmd=…                 run a CLI command
//   vscode://concatn8.kintsugi-bridge/apply?generation=…&token=…     write template files
export function activate(context: vscode.ExtensionContext) {
  context.subscriptions.push(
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

export function deactivate() {}
