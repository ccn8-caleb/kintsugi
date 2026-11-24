// "Kintsugi: Insert block": pick a published block, answer its parameters,
// and insert the portal's rendering at the cursor, indented to match.
import * as vscode from 'vscode';
import { client } from './auth';
import type { PortalClient } from './client';
import { indentTo, placementHint, promptOrder, type BlockDetail, type Param } from './blocks';

interface Rendered {
  text: string;
  placement: BlockDetail['placement'];
}

async function pickBlock(c: PortalClient): Promise<string | undefined> {
  const { blocks } = await c.get<{ blocks: (BlockDetail & { status: string; category: string })[] }>('/api/v1/template-blocks');
  const latest = new Map<string, BlockDetail & { status: string; category: string }>();
  for (const b of blocks.filter((x) => x.status === 'published')) {
    const cur = latest.get(b.slug);
    if (!cur || b.version > cur.version) latest.set(b.slug, b);
  }
  const pick = await vscode.window.showQuickPick(
    [...latest.values()]
      .sort((a, b) => a.category.localeCompare(b.category) || a.name.localeCompare(b.name))
      .map((b) => ({ label: b.name, description: `${b.category} · ${b.slug} v${b.version}`, detail: b.description, id: b.id })),
    { title: 'Kintsugi: insert which block?', matchOnDescription: true, matchOnDetail: true },
  );
  return pick?.id;
}

/** Asks for each parameter (enums as a pick list); undefined = cancelled. */
async function askValues(block: BlockDetail): Promise<Record<string, unknown> | undefined> {
  const values: Record<string, unknown> = {};
  const required = new Set(block.parametersSchema.required ?? []);
  for (const [name, p] of promptOrder(block.parametersSchema)) {
    const title = `${block.name}: ${p.title ?? name}${required.has(name) ? '' : ' (optional)'}`;
    let answer: string | undefined;
    if (p.enum?.length) {
      const pick = await vscode.window.showQuickPick(p.enum.map(String), { title, placeHolder: p.description });
      if (pick === undefined) return undefined;
      answer = pick;
    } else if (p.type === 'boolean') {
      const pick = await vscode.window.showQuickPick(['true', 'false'], { title, placeHolder: p.description });
      if (pick === undefined) return undefined;
      answer = pick;
    } else {
      answer = await vscode.window.showInputBox({
        title,
        prompt: p.description,
        value: p.default === undefined ? '' : String(p.default),
        ignoreFocusOut: true,
        validateInput: (v) => validate(p, v, required.has(name)),
      });
      if (answer === undefined) return undefined;
    }
    if (answer === '') continue; // the portal applies the default
    values[name] = p.type === 'integer' || p.type === 'number' ? Number(answer) : p.type === 'boolean' ? answer === 'true' : answer;
  }
  return values;
}

function validate(p: Param, v: string, required: boolean): string | undefined {
  if (v === '') return required && p.default === undefined ? 'Required.' : undefined;
  if ((p.type === 'integer' || p.type === 'number') && Number.isNaN(Number(v))) return 'Enter a number.';
  if (p.type === 'integer' && !Number.isInteger(Number(v))) return 'Enter a whole number.';
  if (p.pattern && !new RegExp(p.pattern).test(v)) return `Must match ${p.pattern}.`;
  return undefined;
}

export async function insertBlock(arg?: { data?: { id?: string } }): Promise<void> {
  const editor = vscode.window.activeTextEditor;
  if (!editor) throw new Error('Kintsugi: open the file to insert into first.');
  const c = await client();
  if (!c) throw new Error('Kintsugi: sign in first (Kintsugi: Sign in).');
  const id = arg?.data?.id ?? (await pickBlock(c));
  if (!id) return;
  const block = await c.get<BlockDetail>(`/api/v1/template-blocks/${encodeURIComponent(id)}`);
  const values = await askValues(block);
  if (!values) return;
  const rendered = await c.post<Rendered>(`/api/v1/template-blocks/${encodeURIComponent(id)}/render`, { values });

  const pos = editor.selection.active;
  const lineIndent = editor.document.lineAt(pos.line).text.slice(0, pos.character);
  const text = indentTo(rendered.text, /^\s*$/.test(lineIndent) ? lineIndent : '');
  await editor.edit((e) => e.replace(editor.selection, text));
  const hint = placementHint(rendered.placement);
  void vscode.window.showInformationMessage(`Kintsugi: inserted ${block.name}.${hint ? ` It normally goes ${hint}.` : ''}`);
}
