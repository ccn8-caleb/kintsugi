// Long tables on phones. Each row is a card there (global.css), so a page of 50
// rows would scroll for metres: show the first few, and more on request.
// Wider screens always show every row; CSS decides, so rotating a phone works.

export const FIRST = 5;
export const STEP = 10;

/** Rows shown after one more press, and what the button says before it (null: nothing is hidden). */
export function moreRows(total: number, limit: number): { next: number; label: string } | null {
  const hidden = total - limit;
  if (hidden <= 0) return null;
  // Don't leave a button for a row or two.
  const step = hidden <= STEP + 2 ? hidden : STEP;
  return { next: limit + step, label: `Show ${step} more (${limit} of ${total} shown)` };
}

// By tbody id where there is one: pages that refresh replace the whole table,
// and that must not fold up what someone has opened.
const limits = new Map<string | HTMLTableElement, number>();
const keyOf = (table: HTMLTableElement) => table.tBodies[0]?.id || table;

/** Folds a table's rows beyond its limit. Safe to call again after every redraw. */
export function foldRows(table: HTMLTableElement): void {
  const wrap = table.closest<HTMLElement>('.table-wrap');
  const body = table.tBodies[0];
  // Tables being edited stay whole: a hidden field could block saving.
  if (!wrap || !body || body.querySelector('input, textarea')) return;
  const key = keyOf(table);
  const rows = [...body.rows];
  const limit = limits.get(key) ?? FIRST;
  const more = moreRows(rows.length, limit);
  rows.forEach((row, i) => row.classList.toggle('phone-folded', more !== null && i >= limit));

  let bar = wrap.nextElementSibling as HTMLElement | null;
  if (!bar?.classList.contains('phone-more')) {
    if (!more) return;
    bar = document.createElement('div');
    bar.className = 'btn-row phone-more';
    const button = Object.assign(document.createElement('button'), { type: 'button', className: 'btn-ceramic btn-subtle' });
    button.addEventListener('click', () => {
      const current = wrap.querySelector('table');
      if (!current) return;
      const from = limits.get(keyOf(current)) ?? FIRST;
      const count = current.tBodies[0]?.rows.length ?? 0;
      limits.set(keyOf(current), moreRows(count, from)?.next ?? from);
      foldRows(current);
      // Carry on reading from the first new row, also with a keyboard or screen reader.
      const row = current.tBodies[0]?.rows[from];
      if (row) {
        row.tabIndex = -1;
        row.focus({ preventScroll: true });
      }
    });
    bar.append(button);
    wrap.after(bar);
    // "Load older" comes after every row is open, so what it loads is open too.
    bar.parentElement?.querySelector(':scope > .load-more-row button')?.addEventListener('click', () => {
      const current = wrap.querySelector('table');
      if (current) limits.set(keyOf(current), Infinity);
    });
  }
  bar.hidden = more === null;
  const button = bar.querySelector('button')!;
  if (more && button.textContent !== more.label) button.textContent = more.label;
}
