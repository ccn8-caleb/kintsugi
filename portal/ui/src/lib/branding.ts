// Portal name and sign-in message from Settings → Branding. The name is cached
// in localStorage so the inline scripts in BaseHead/KintsugiLogo can show it
// before first paint on later visits.

export interface Branding {
  name: string;
  loginMessage: string;
}

export const DEFAULT_NAME = 'Kintsugi';
const NAME_KEY = 'kintsugi_brand_name';
const DEFAULT_TITLE = 'Kintsugi Infrastructure Portal';

/** The <title> suffix after "Page — ". */
export const portalTitle = (name: string): string => (name === DEFAULT_NAME ? DEFAULT_TITLE : name);

/** Shows name in every wordmark and the tab title, and remembers it for next time. */
export function applyBrandName(name: string): void {
  try {
    if (name === DEFAULT_NAME) localStorage.removeItem(NAME_KEY);
    else localStorage.setItem(NAME_KEY, name);
  } catch {
    // Storage blocked: the name still applies to this page.
  }
  document.querySelectorAll<HTMLElement>('.brand-wordmark').forEach((el) => {
    el.textContent = name;
  });
  const sep = document.title.lastIndexOf(' — ');
  if (sep >= 0) document.title = `${document.title.slice(0, sep)} — ${portalTitle(name)}`;
}

/** Branding from the public auth config (no session needed). */
export async function fetchBranding(): Promise<Branding | null> {
  try {
    const res = await fetch('/api/v1/auth/config');
    if (!res.ok) return null;
    return ((await res.json()) as { branding?: Branding }).branding ?? null;
  } catch {
    return null;
  }
}
