// Tabs within one page (the template builder). The current tab is kept in the
// address (#history), so a reload or a shared link opens it, but switching
// doesn't add to the browser's history: Back leaves the page.

export interface Tabs {
  current(): string;
  select(name: string): void;
}

/** Buttons with data-tab in list; each controls the panel in its aria-controls. */
export function bindTabs(list: HTMLElement, onChange: (name: string) => void): Tabs {
  const tabs = [...list.querySelectorAll<HTMLButtonElement>('[role="tab"]')];
  const named = (name: string) => tabs.find((t) => t.dataset.tab === name);
  let current = '';

  const select = (name: string) => {
    const tab = named(name) ?? tabs[0];
    current = tab.dataset.tab!;
    for (const t of tabs) {
      t.setAttribute('aria-selected', String(t === tab));
      t.tabIndex = t === tab ? 0 : -1;
      document.getElementById(t.getAttribute('aria-controls')!)!.hidden = t !== tab;
    }
    tab.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    const hash = tab === tabs[0] ? '' : `#${current}`;
    if (location.hash !== hash) history.replaceState(null, '', location.pathname + location.search + hash);
    onChange(current);
  };

  list.addEventListener('click', (e) => {
    const tab = (e.target as HTMLElement).closest<HTMLButtonElement>('[role="tab"]');
    if (tab) select(tab.dataset.tab!);
  });
  list.addEventListener('keydown', (e) => {
    const i = tabs.findIndex((t) => t.dataset.tab === current);
    const to = { ArrowRight: (i + 1) % tabs.length, ArrowLeft: (i - 1 + tabs.length) % tabs.length, Home: 0, End: tabs.length - 1 }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    select(tabs[to].dataset.tab!);
    tabs[to].focus();
  });
  window.addEventListener('hashchange', () => select(location.hash.slice(1)));
  select(location.hash.slice(1));
  return { current: () => current, select };
}
