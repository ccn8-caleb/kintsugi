// Template builder API client and types (mirrors internal/templates and
// internal/db/templates.go on the server).

export type Status = 'draft' | 'in_review' | 'published' | 'deprecated';
export type Format = 'k8s-yaml' | 'gha-yaml' | 'yaml' | 'json' | 'hcl';
export type Category = 'kubernetes' | 'terraform' | 'cicd' | 'dockerfile' | 'config';

export const FORMATS: { value: Format; label: string }[] = [
  { value: 'k8s-yaml', label: 'Kubernetes YAML' },
  { value: 'gha-yaml', label: 'GitHub Actions YAML' },
  { value: 'yaml', label: 'YAML' },
  { value: 'json', label: 'JSON' },
  { value: 'hcl', label: 'Terraform (HCL)' },
];

export const CATEGORIES: { value: Category; label: string }[] = [
  { value: 'kubernetes', label: 'Kubernetes' },
  { value: 'terraform', label: 'Terraform' },
  { value: 'cicd', label: 'CI/CD' },
  { value: 'dockerfile', label: 'Dockerfile' },
  { value: 'config', label: 'Config' },
];

export interface Param {
  type: 'string' | 'integer' | 'number' | 'boolean';
  title?: string;
  description?: string;
  default?: unknown;
  enum?: unknown[];
  pattern?: string;
  minLength?: number;
  maxLength?: number;
  minimum?: number;
  maximum?: number;
}

export interface Schema {
  properties?: Record<string, Param>;
  required?: string[];
}

export interface Placement {
  mode: string;
  select?: Record<string, string>;
  path?: string;
  strategy?: string;
  address?: string;
}

export interface Instance {
  block: string;
  bind?: Record<string, string>;
  select?: Record<string, string>;
  address?: string;
  override?: string;
}

export interface FileSpec {
  path: string;
  format: Format;
  /** The file as text, and what came from blocks; missing in versions stored as a list of blocks. */
  text?: string;
  frames?: Frame[];
  blocks?: Instance[];
}

/** Lines of a file that a block added (0-based, end is the line after the last). */
export interface Frame {
  block: string;
  slug: string;
  name: string;
  version: number;
  start: number;
  end: number;
  original: string;
}

/** A file as the template builder works on it. */
export type TextFile = Required<Pick<FileSpec, 'path' | 'format' | 'text' | 'frames'>>;

export interface Composition {
  files: FileSpec[];
}

interface Meta {
  id: string;
  slug: string;
  version: number;
  name: string;
  description: string;
  status: Status;
  reviewNote?: string;
  createdBy: string;
  reviewedBy?: string;
  publishedAt?: string;
  createdAt: string;
  updatedAt: string;
  /** Hidden from the library and pickers (still readable by id). */
  hiddenAt?: string;
  /** What still refers to this version (single-item GETs only). */
  usage?: { generations: number; pinnedBy: number };
}

export interface Block extends Meta {
  category: Category;
  format: Format;
  body: string;
  placement: Placement;
  requires: string[];
  parametersSchema: Schema;
}

export interface Template extends Meta {
  parametersSchema: Schema;
  composition: Composition;
  exampleValues: Record<string, unknown>;
  /** Blocks that couldn't be placed in the text (getTemplateText only). */
  problems?: Problem[];
}

/** Editable fields of a block, as sent to the API. */
export type BlockInput = Pick<Block, 'slug' | 'name' | 'description' | 'category' | 'format' | 'body' | 'placement' | 'requires' | 'parametersSchema'>;
export type TemplateInput = Pick<Template, 'slug' | 'name' | 'description' | 'parametersSchema' | 'composition' | 'exampleValues'>;

export interface Problem {
  file?: string;
  instance: number;
  block?: string;
  param?: string;
  message: string;
}

export interface PolicyResult {
  exitCode: number;
  warnings: string[];
  findings: {
    ruleId: string;
    resourceKind: string;
    resourceName: string;
    status: 'pass' | 'drift' | 'violation';
    missingKeys: string[];
    details?: Record<string, unknown>;
  }[];
}

export interface PreviewResult {
  files: { path: string; format: Format; content: string }[];
  problems: Problem[];
  values: Record<string, unknown>;
  policy?: PolicyResult;
}

export interface PreviewRequest {
  templateId?: string;
  composition?: Composition;
  parametersSchema?: Schema;
  values?: Record<string, unknown>;
  inlineBlocks?: Record<string, BlockInput>;
}

/** Result of a write: the saved object, or an error with validation problems. */
export type Saved<T> = { ok: true; data: T } | { ok: false; status: number; error: string; problems: string[]; parameters: Record<string, string> };

async function send<T>(method: string, url: string, body?: unknown): Promise<Saved<T>> {
  const res = await fetch(url, {
    method,
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (res.status === 401) {
    window.location.href = '/login';
  }
  const json = await res.json().catch(() => ({}));
  if (!res.ok) {
    return { ok: false, status: res.status, error: json.error ?? `HTTP ${res.status}`, problems: json.problems ?? [], parameters: json.parameters ?? {} };
  }
  return { ok: true, data: json as T };
}

async function get<T>(url: string): Promise<T> {
  const r = await send<T>('GET', url);
  if (!r.ok) throw new Error(r.error);
  return r.data;
}

/** withHidden (admins): include hidden versions. */
export const listBlocks = (withHidden = false) =>
  get<{ blocks: Block[] }>(`/api/v1/template-blocks${withHidden ? '?hidden=1' : ''}`).then((r) => r.blocks);
export const getBlock = (id: string) => get<Block>(`/api/v1/template-blocks/${encodeURIComponent(id)}`);
export const listTemplates = (withHidden = false) =>
  get<{ templates: Template[] }>(`/api/v1/templates${withHidden ? '?hidden=1' : ''}`).then((r) => r.templates);
export const getTemplate = (id: string) => get<Template>(`/api/v1/templates/${encodeURIComponent(id)}`);


/** With every file as text and frames, also in versions stored as a list of blocks. */
const asText = (t: Template): Template => ({
  ...t,
  composition: { files: t.composition.files.map((f) => ({ path: f.path, format: f.format, text: f.text ?? '', frames: f.frames ?? [] })) },
});
export const getTemplateText = (id: string) => get<Template>(`/api/v1/templates/${encodeURIComponent(id)}?as=text`).then(asText);
export const listTemplateTexts = (withHidden = false) =>
  get<{ templates: Template[] }>(`/api/v1/templates?as=text${withHidden ? '&hidden=1' : ''}`).then((r) => r.templates.map(asText));

/** Adds a block's text to a file where the block says it goes. parameters are problems with its settings. */
export async function addBlock(file: TextFile, block: string, bind: Record<string, string>): Promise<{ ok: true; file: TextFile; added: number[] } | { ok: false; error: string; parameters: Record<string, string> }> {
  // The path doesn't matter for where a block goes.
  const r = await send<{ file: FileSpec; added: number[] }>('POST', '/api/v1/templates/add-block', { file: { ...file, path: '' }, block, bind });
  if (!r.ok) return { ok: false, error: r.error, parameters: r.parameters };
  return { ok: true, file: { ...file, text: r.data.file.text ?? '', frames: r.data.file.frames ?? [] }, added: r.data.added };
}

export function saveBlock(id: string | null, input: BlockInput): Promise<Saved<Block>> {
  return id ? send('PUT', `/api/v1/template-blocks/${encodeURIComponent(id)}`, input) : send('POST', '/api/v1/template-blocks', input);
}

export function saveTemplate(id: string | null, input: TemplateInput): Promise<Saved<Template>> {
  return id ? send('PUT', `/api/v1/templates/${encodeURIComponent(id)}`, input) : send('POST', '/api/v1/templates', input);
}

export type LifecycleAction = 'submit' | 'publish' | 'request-changes' | 'deprecate' | 'new-version';

export function lifecycle<T>(kind: 'block' | 'template', id: string, action: LifecycleAction, note?: string): Promise<Saved<T>> {
  const base = kind === 'block' ? '/api/v1/template-blocks' : '/api/v1/templates';
  return send('POST', `${base}/${encodeURIComponent(id)}/${action}`, note ? { note } : undefined);
}

export function preview(req: PreviewRequest): Promise<Saved<PreviewResult>> {
  return send('POST', '/api/v1/templates/preview', req);
}

export const STATUS_LABEL: Record<Status, string> = {
  draft: 'draft',
  in_review: 'in review',
  published: 'published',
  deprecated: 'deprecated',
};

/** Groups versions by slug: items arrive sorted by slug, newest version first. */
export function bySlug<T extends Meta>(items: T[]): Map<string, T[]> {
  const out = new Map<string, T[]>();
  for (const item of items) {
    const list = out.get(item.slug) ?? [];
    list.push(item);
    out.set(item.slug, list);
  }
  return out;
}

/** The version to offer for use: the newest published one. */
export function latestPublished<T extends Meta>(versions: T[]): T | undefined {
  return versions.find((v) => v.status === 'published');
}

/** The unpublished (draft or in review) version, if any; at most one exists. */
export function openVersion<T extends Meta>(versions: T[]): T | undefined {
  return versions.find((v) => v.status === 'draft' || v.status === 'in_review');
}

/** Reads ?id= from the current URL. */
export function idFromURL(): string | null {
  return new URLSearchParams(window.location.search).get('id');
}

export function deleteVersion(kind: 'block' | 'template', id: string): Promise<Saved<{ deleted: string }>> {
  const base = kind === 'block' ? '/api/v1/template-blocks' : '/api/v1/templates';
  return send('DELETE', `${base}/${encodeURIComponent(id)}`);
}

export function setHidden(kind: 'block' | 'template', id: string, hidden: boolean): Promise<Saved<unknown>> {
  const base = kind === 'block' ? '/api/v1/template-blocks' : '/api/v1/templates';
  return send('POST', `${base}/${encodeURIComponent(id)}/${hidden ? 'hide' : 'unhide'}`);
}
