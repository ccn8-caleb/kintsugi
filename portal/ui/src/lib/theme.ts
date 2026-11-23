// Light/dark theme toggle. The initial theme is applied before first paint by
// the inline script in components/BaseHead.astro (same storage key).
const STORAGE_KEY = 'kintsugi_theme';

const isDark = () => document.documentElement.dataset.theme !== 'light';

export function bindThemeToggle(button: HTMLButtonElement | null): void {
  if (!button) return;
  const syncLabel = () => {
    button.textContent = isDark() ? '☀ Light' : '☾ Dark';
  };
  syncLabel();
  button.addEventListener('click', () => {
    const next = isDark() ? 'light' : 'dark';
    document.documentElement.dataset.theme = next;
    try {
      localStorage.setItem(STORAGE_KEY, next);
    } catch {
      // Storage unavailable (private mode): the choice lasts for this page only.
    }
    syncLabel();
  });
}
