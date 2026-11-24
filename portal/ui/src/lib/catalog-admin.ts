// Delete / hide / unhide buttons for one template or block version, shared by
// the composer and the block editor (rules: docs/design/policy-studio.md §6;
// the server enforces them, this only hides what can't apply).
import type { Operator } from './api';
import { deleteVersion, setHidden, type Block, type Template } from './catalog';
import { openConfirmModal } from './modal';

type Kind = 'block' | 'template';
type Version = Pick<Block | Template, 'id' | 'name' | 'version' | 'status' | 'createdBy' | 'hiddenAt' | 'usage'>;

const $ = (id: string) => document.getElementById(id) as HTMLButtonElement | null;

/** Shows the buttons that apply to this version and role. */
export function syncVersionAdmin(item: Version | null, me: Operator | null): void {
  const admin = me?.role === 'admin';
  const unpublished = item?.status === 'draft' || item?.status === 'in_review';
  const released = item?.status === 'published' || item?.status === 'deprecated';
  const mine = Boolean(item && me && item.createdBy.toLowerCase() === me.email.toLowerCase());
  const inUse = Boolean(item?.usage && (item.usage.generations > 0 || item.usage.pinnedBy > 0));
  const del = $('delete-version-btn');
  const hide = $('hide-version-btn');
  const unhide = $('unhide-version-btn');
  if (del) del.hidden = !item || !((unpublished && (mine || admin)) || (released && admin && !inUse));
  if (hide) hide.hidden = !(item && admin && released && !item.hiddenAt);
  if (unhide) unhide.hidden = !(item && admin && item.hiddenAt);
}

/** Wires the buttons once. current returns the version on screen; done runs after a change. */
export function bindVersionAdmin(kind: Kind, current: () => Version | null, onError: (message: string) => void, afterHideChange: () => void): void {
  const what = kind === 'block' ? 'block' : 'template';
  $('delete-version-btn')?.addEventListener('click', async () => {
    const item = current();
    if (!item) return;
    const confirmed = await openConfirmModal({
      title: `Delete ${item.name} v${item.version}?`,
      description: `This permanently removes this ${what} version. Other versions are kept.`,
      confirmLabel: 'Delete version',
      requireCode: false,
      danger: true,
    });
    if (confirmed === null) return;
    const r = await deleteVersion(kind, item.id);
    if (!r.ok) return onError(r.error);
    window.location.href = '/templates';
  });
  for (const [id, hidden] of [['hide-version-btn', true], ['unhide-version-btn', false]] as const) {
    $(id)?.addEventListener('click', async () => {
      const item = current();
      if (!item) return;
      const r = await setHidden(kind, item.id, hidden);
      if (!r.ok) return onError(r.error);
      afterHideChange();
    });
  }
}
