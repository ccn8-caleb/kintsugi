import * as vscode from 'vscode';

export function activate(context: vscode.ExtensionContext) {
  context.subscriptions.push(
    vscode.window.registerUriHandler({
      async handleUri(uri: vscode.Uri) {
        if (uri.path !== '/terminal') return;

        const cmd = new URLSearchParams(uri.query).get('cmd');
        if (!cmd) return;

        // Modal confirmation ensures no webpage can silently execute shell commands
        const choice = await vscode.window.showInformationMessage(
          `Run Kintsugi command in VSCode terminal?\n\n${cmd}`,
          { modal: true },
          'Run'
        );
        if (choice !== 'Run') return;

        const terminal =
          vscode.window.activeTerminal ?? vscode.window.createTerminal('Kintsugi');
        terminal.show();
        terminal.sendText(cmd);
      },
    })
  );
}

export function deactivate() {}