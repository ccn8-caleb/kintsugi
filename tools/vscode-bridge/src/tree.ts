// The Kintsugi sidebar: templates, blocks and policy rules from the portal,
// as the signed-in user sees them.
import * as vscode from 'vscode';
import { client, onDidChangeSession } from './auth';
import type { PortalClient } from './client';

interface CatalogItem {
  id: string;
  slug: string;
  name: string;
  version: number;
  description: string;
  status: 'draft' | 'in_review' | 'published' | 'deprecated';
  category?: string;
  format?: string;
}

interface PolicyEntry {
  id: string;
  rule?: { description: string; severity: string; scope: string; environment: string; file?: string };
  change?: { status: string; action: string; createdBy: string; definition?: { description: string; severity: string } };
  state: 'active' | 'draft' | 'in_review' | 'approved';
  stale: boolean;
}

const STATE_LABEL: Record<PolicyEntry['state'], string> = {
  active: '',
  draft: 'draft',
  in_review: 'in review',
  approved: 'approved, not in repo yet',
};

export class Node extends vscode.TreeItem {
  constructor(
    label: string,
    collapsible: vscode.TreeItemCollapsibleState,
    readonly kind: 'group' | 'category' | 'template' | 'block' | 'policy' | 'message',
    readonly children: Node[] = [],
    readonly data?: CatalogItem | PolicyEntry,
  ) {
    super(label, collapsible);
  }
}

/** Latest published version per slug (else the newest version). */
function latestPerSlug<T extends CatalogItem>(items: T[]): T[] {
  const bySlug = new Map<string, T>();
  for (const item of items) {
    const cur = bySlug.get(item.slug);
    const better =
      !cur || (item.status === 'published' && cur.status !== 'published') || (item.status === cur.status && item.version > cur.version);
    if (better) bySlug.set(item.slug, item);
  }
  return [...bySlug.values()].sort((a, b) => a.name.localeCompare(b.name));
}

function catalogNode(item: CatalogItem, kind: 'template' | 'block', c: PortalClient): Node {
  const n = new Node(item.name, vscode.TreeItemCollapsibleState.None, kind, [], item);
  n.description = `v${item.version}${item.status === 'published' ? '' : ` · ${item.status.replace('_', ' ')}`}`;
  n.tooltip = new vscode.MarkdownString(`**${item.name}** \`${item.slug}\` v${item.version}\n\n${item.description || ''}`);
  n.iconPath = new vscode.ThemeIcon(kind === 'template' ? 'file-code' : 'symbol-snippet');
  n.contextValue = `${kind}-${item.status}`;
  const path = kind === 'template' ? `/templates/use?id=${item.id}` : `/templates/blocks/edit?id=${item.id}`;
  n.command = { command: 'kintsugi.openInPortal', title: 'Open in portal', arguments: [c.page(path)] };
  return n;
}

function policyNode(e: PolicyEntry, c: PortalClient): Node {
  const def = e.change?.definition ?? e.rule;
  const n = new Node(e.id, vscode.TreeItemCollapsibleState.None, 'policy', [], e);
  n.description = [def?.severity, STATE_LABEL[e.state], e.stale ? 'edited in repo' : ''].filter(Boolean).join(' · ');
  n.tooltip = new vscode.MarkdownString(`**${e.id}**\n\n${def?.description ?? ''}${e.change ? `\n\nOpen change by ${e.change.createdBy}: ${e.change.status.replace('_', ' ')}` : ''}`);
  n.iconPath = new vscode.ThemeIcon(e.state === 'active' ? 'shield' : 'git-pull-request-draft');
  n.contextValue = e.rule ? 'policy-in-repo' : 'policy-new';
  n.command = e.rule?.file
    ? { command: 'kintsugi.openPolicyFile', title: 'Open rule file', arguments: [e.rule.file] }
    : { command: 'kintsugi.openInPortal', title: 'Open in portal', arguments: [c.page('/settings#policies')] };
  return n;
}

export class CatalogTree implements vscode.TreeDataProvider<Node> {
  private readonly changed = new vscode.EventEmitter<void>();
  readonly onDidChangeTreeData = this.changed.event;

  constructor(context: vscode.ExtensionContext) {
    context.subscriptions.push(this.changed, onDidChangeSession(() => this.refresh()));
  }

  refresh(): void {
    this.changed.fire();
  }

  getTreeItem(n: Node): vscode.TreeItem {
    return n;
  }

  async getChildren(parent?: Node): Promise<Node[]> {
    if (parent) return parent.children;
    const c = await client();
    if (!c) return []; // the welcome view offers "Sign in"
    try {
      const [templates, blocks, policies] = await Promise.all([
        c.get<{ templates: CatalogItem[] }>('/api/v1/templates'),
        c.get<{ blocks: CatalogItem[] }>('/api/v1/template-blocks'),
        c.get<{ rules: PolicyEntry[]; problems: string[] }>('/api/v1/policies'),
      ]);
      const byCategory = new Map<string, Node[]>();
      for (const b of latestPerSlug(blocks.blocks)) {
        const key = b.category ?? 'other';
        byCategory.set(key, [...(byCategory.get(key) ?? []), catalogNode(b, 'block', c)]);
      }
      const categories = [...byCategory.entries()]
        .sort(([a], [b]) => a.localeCompare(b))
        .map(([cat, nodes]) => {
          const n = new Node(cat, vscode.TreeItemCollapsibleState.Collapsed, 'category', nodes);
          n.description = String(nodes.length);
          return n;
        });
      const group = (label: string, icon: string, children: Node[], expanded = true) => {
        const n = new Node(label, expanded ? vscode.TreeItemCollapsibleState.Expanded : vscode.TreeItemCollapsibleState.Collapsed, 'group', children);
        n.iconPath = new vscode.ThemeIcon(icon);
        n.description = String(children.length);
        return n;
      };
      const policyNodes = policies.rules.map((e) => policyNode(e, c));
      for (const p of policies.problems) {
        const n = new Node(p, vscode.TreeItemCollapsibleState.None, 'message');
        n.iconPath = new vscode.ThemeIcon('warning');
        policyNodes.push(n);
      }
      return [
        group('Templates', 'files', latestPerSlug(templates.templates).map((t) => catalogNode(t, 'template', c))),
        group('Blocks', 'symbol-snippet', categories, false),
        group('Policy rules', 'shield', policyNodes),
      ];
    } catch (err) {
      const n = new Node((err as Error).message, vscode.TreeItemCollapsibleState.None, 'message');
      n.iconPath = new vscode.ThemeIcon('error');
      return [n];
    }
  }
}
