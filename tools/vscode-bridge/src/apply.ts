// Handles vscode://concatn8.kintsugi-bridge/apply?generation=…&token=… :
// fetch a template generation from the portal, review it, write the chosen
// files as one undoable WorkspaceEdit, and report back.
import * as fs from 'node:fs/promises';
import * as path from 'node:path';
import * as vscode from 'vscode';
import { resolveInRepo } from './paths';
import { fetchGeneration, generationLabel, parseApplyQuery, portalBaseUrl, PortalError, reportApplied } from './portal';
import { classify, summarize, type Change } from './review';

/** Scheme of the read-only documents that show generated content in diffs. */
export const GENERATED_SCHEME = 'kintsugi-generated';
const generated = new Map<string, string>();

export const generatedContent: vscode.TextDocumentContentProvider = {
  provideTextDocumentContent: (uri) => generated.get(uri.path) ?? '',
};

interface Item extends vscode.QuickPickItem {
  change: Change;
}

export async function handleApplyUri(uri: vscode.Uri): Promise<void> {
  try {
    await apply(uri);
  } catch (err) {
    const message = err instanceof PortalError ? err.message : `Kintsugi: ${(err as Error).message}`;
    void vscode.window.showErrorMessage(message);
  }
}

/** The workspace folder to write into: kintsugi.repoRoot, the only folder, or the user's pick. */
async function repoFolder(): Promise<vscode.WorkspaceFolder | undefined> {
  const folders = (vscode.workspace.workspaceFolders ?? []).filter((f) => f.uri.scheme === 'file');
  if (folders.length === 0) {
    throw new PortalError('Kintsugi: open your repository folder in VSCode first, then use "Open in VSCode" in the portal again.');
  }
  const setting = (vscode.workspace.getConfiguration('kintsugi').get<string>('repoRoot') ?? '').trim();
  if (setting) {
    const match = folders.find((f) => f.name === setting || path.resolve(f.uri.fsPath) === path.resolve(setting));
    if (!match) throw new PortalError(`Kintsugi: kintsugi.repoRoot is "${setting}", but no open workspace folder matches it.`);
    return match;
  }
  if (folders.length === 1) return folders[0];
  return vscode.window.showWorkspaceFolderPick({ placeHolder: 'Kintsugi: which folder is your repository?', ignoreFocusOut: true });
}

async function readIfExists(file: string): Promise<string | undefined> {
  try {
    return await fs.readFile(file, 'utf8');
  } catch (err) {
    if ((err as NodeJS.ErrnoException).code === 'ENOENT') return undefined;
    throw err;
  }
}

async function apply(uri: vscode.Uri): Promise<void> {
  const { generation: id, token } = parseApplyQuery(uri.query);
  const base = portalBaseUrl(vscode.workspace.getConfiguration('kintsugi').get<string>('portalUrl') ?? '');
  // Picking the folder comes before the fetch: cancelling here leaves the link usable.
  const folder = await repoFolder();
  if (!folder) return;

  const fetched = await vscode.window.withProgress(
    { location: vscode.ProgressLocation.Notification, title: 'Kintsugi: fetching generated files…' },
    () => fetchGeneration(base, id, token),
  );
  const g = fetched.generation;
  const label = generationLabel(g);
  // A policy change was reviewed and approved in the portal, so its files start ticked.
  const reviewed = g.kind === 'policy';
  const allPaths = fetched.files.map((f) => f.path);

  // The token is spent now; whatever happens next, tell the portal.
  const report = async (written: string[], skipped: string[]) => {
    try {
      await reportApplied(base, id, token, written, skipped);
    } catch (err) {
      void vscode.window.showWarningMessage(`Kintsugi: couldn't report the result to the portal: ${(err as Error).message}`);
    }
  };

  let reported = false;
  try {
    const targets = new Map<string, string>();
    for (const f of fetched.files) targets.set(f.path, await resolveInRepo(folder.uri.fsPath, f.path));
    const changes = await classify(fetched.files, (p) => readIfExists(targets.get(p)!));
    for (const c of changes) generated.set(`/${id}/${c.path}`, c.content);

    const pending = changes.filter((c) => c.status !== 'unchanged');
    const unchanged = changes.length - pending.length;
    if (pending.length === 0) {
      await report([], allPaths);
      reported = true;
      void vscode.window.showInformationMessage(`Kintsugi: all ${changes.length} files of ${label} already match "${folder.name}". Nothing to write.`);
      return;
    }

    const chosen = await review(id, label, folder, pending, unchanged, targets, reviewed);
    const selected = pending.filter((c) => chosen?.has(c.path));
    if (!chosen || selected.length === 0) {
      await report([], allPaths);
      reported = true;
      return;
    }

    const overwrites = selected.filter((c) => c.status === 'changed').length;
    const deletes = selected.filter((c) => c.status === 'deleted').length;
    const writes = selected.length - deletes;
    const what = [
      writes > 0 ? `write ${writes} file${writes === 1 ? '' : 's'}` : '',
      deletes > 0 ? `delete ${deletes} file${deletes === 1 ? '' : 's'}` : '',
    ].filter(Boolean).join(' and ');
    const confirm = await vscode.window.showWarningMessage(
      `${what[0].toUpperCase()}${what.slice(1)} from ${label} in "${folder.name}"?`,
      {
        modal: true,
        detail: (overwrites > 0 ? `${overwrites} existing file${overwrites === 1 ? ' is' : 's are'} overwritten. ` : '') +
          'Edit › Undo reverts the whole change.' + (reviewed ? ' Commit the result so the portal sees it.' : ''),
      },
      'Write files',
    );
    if (confirm !== 'Write files') {
      await report([], allPaths);
      reported = true;
      return;
    }

    await write(label, selected, targets);
    const { written, skipped } = summarize(changes, new Set(selected.map((c) => c.path)));
    await report(written, skipped);
    reported = true;

    const firstWritten = selected.find((c) => c.status !== 'deleted');
    const open = await vscode.window.showInformationMessage(
      `Kintsugi: applied ${written.length} file change${written.length === 1 ? '' : 's'} from ${label}. Edit › Undo reverts them.` +
        (reviewed ? ' Commit them so the portal picks the change up.' : ''),
      ...(firstWritten ? ['Open'] : []),
    );
    if (open === 'Open' && firstWritten) await vscode.window.showTextDocument(vscode.Uri.file(targets.get(firstWritten.path)!));
  } finally {
    if (!reported) await report([], allPaths);
  }
}

/** Lets the user tick files (new: ticked, changed: unticked; all ticked for a reviewed policy change) and open diffs. Undefined = cancelled. */
async function review(
  id: string,
  label: string,
  folder: vscode.WorkspaceFolder,
  pending: Change[],
  unchanged: number,
  targets: Map<string, string>,
  reviewed = false,
): Promise<Set<string> | undefined> {
  const qp = vscode.window.createQuickPick<Item>();
  qp.canSelectMany = true;
  qp.ignoreFocusOut = true; // stay open while diffs are viewed
  qp.title = `Kintsugi: ${label} → ${folder.name}`;
  qp.placeholder =
    'Tick the files to write, then press Enter. Changed files are only overwritten if ticked.' +
    (unchanged > 0 ? ` (${unchanged} unchanged file${unchanged === 1 ? '' : 's'} not shown)` : '');
  const describe: Record<Exclude<Change['status'], 'unchanged'>, [string, string, string]> = {
    new: ['new file', 'new-file', 'Preview'],
    changed: ['changed: overwrites your version', 'diff-modified', 'Compare with the current file'],
    deleted: ['deletes this file', 'trash', 'Show the file to be deleted'],
  };
  const items: Item[] = pending.map((c) => {
    const [description, icon, tooltip] = describe[c.status as Exclude<Change['status'], 'unchanged'>];
    return { label: c.path, description, iconPath: new vscode.ThemeIcon(icon), buttons: [{ iconPath: new vscode.ThemeIcon('diff'), tooltip }], change: c };
  });
  qp.items = items;
  qp.selectedItems = items.filter((i) => reviewed || i.change.status === 'new');

  return new Promise((resolve) => {
    let done = false;
    qp.onDidTriggerItemButton(({ item }) => void showDiff(id, item.change, targets.get(item.change.path)!));
    qp.onDidAccept(() => {
      done = true;
      resolve(new Set(qp.selectedItems.map((i) => i.change.path)));
      qp.hide();
    });
    qp.onDidHide(() => {
      if (!done) resolve(undefined);
      qp.dispose();
    });
    qp.show();
  });
}

async function showDiff(id: string, c: Change, target: string): Promise<void> {
  const right = vscode.Uri.from({ scheme: GENERATED_SCHEME, path: `/${id}/${c.path}` });
  const options = { preview: true, preserveFocus: true };
  if (c.status === 'new') {
    await vscode.commands.executeCommand('vscode.open', right, options);
  } else if (c.status === 'deleted') {
    await vscode.commands.executeCommand('vscode.open', vscode.Uri.file(target), options);
  } else {
    await vscode.commands.executeCommand('vscode.diff', vscode.Uri.file(target), right, `${c.path} (current ↔ generated)`, options);
  }
}

/** Writes all chosen files in one WorkspaceEdit, so one Undo reverts them. */
async function write(label: string, selected: Change[], targets: Map<string, string>): Promise<void> {
  const edit = new vscode.WorkspaceEdit();
  const meta: vscode.WorkspaceEditEntryMetadata = { label: `Kintsugi: ${label}`, needsConfirmation: false };
  const overwritten: vscode.Uri[] = [];
  for (const c of selected) {
    const uri = vscode.Uri.file(targets.get(c.path)!);
    if (c.status === 'new') {
      edit.createFile(uri, { contents: Buffer.from(c.content, 'utf8') }, meta);
    } else if (c.status === 'deleted') {
      edit.deleteFile(uri, { ignoreIfNotExists: true }, meta);
    } else {
      const doc = await vscode.workspace.openTextDocument(uri);
      edit.replace(uri, new vscode.Range(doc.positionAt(0), doc.positionAt(doc.getText().length)), c.content, meta);
      overwritten.push(uri);
    }
  }
  if (!(await vscode.workspace.applyEdit(edit))) {
    throw new Error('VSCode could not apply the change (a file may have changed in the meantime). Nothing was written.');
  }
  for (const uri of overwritten) await (await vscode.workspace.openTextDocument(uri)).save();
}
