# Visual Expectations: the *Ruri-gawara* Ceramic UI Contract

> **Status:** Canonical. Every new portal view and every polish pass follows this file. · **Written:** 2026-11-24 against `development` @ `a8bb0f7` · **Updated:** 2026-11-24 after the Item 11 polish pass (§6)
> **Sources of truth:** `portal/ui/src/styles/global.css` (tokens and components), `components/BaseHead.astro` (fonts and theme boot), `components/KintsugiLogo.astro` (brandmark), `layouts/ControlTowerLayout.astro` (shell), `lib/modal.ts` (dialogs), `lib/status.ts` and `lib/dashboard.ts` (status tones).
> **Roadmap:** Item 11 in [`design/portal-roadmap.md`](./design/portal-roadmap.md). §6 below is the acceptance list for the Item 11 polish pass.

How to read this file:

- **MUST / MUST NOT** are rules. A pull request that breaks one needs a reason in its description.
- **Current** describes what the code does today. Where it differs from the rule, the gap is listed in §6.
- Hex values here are copied from `global.css`. If they ever disagree, the CSS wins and this file gets updated in the same pull request.

---

## 1. Aesthetic and theme system

### 1.1 Design language

*Ruri-gawara* (瑠璃瓦, lapis-glazed roof tile) is a **glazed ceramic** look: cobalt glaze on raised surfaces, a pale top rim where light catches the edge, a dark lower rim where the surface meets the kiln floor, and recessed **wells** for anything you type into or read data from. Gold appears only where the Kintsugi idea (a repaired break) is the point: the emblem seam and the 2FA dot.

There are two themes:

| Theme | `data-theme` | Character |
|---|---|---|
| ***Night Kiln*** (dark, default) | `dark`, or no attribute | Near-black blue canvas, cobalt glaze, cool pale-blue rims. |
| ***Daylight Washi*** (light) | `light` | Paper-white surfaces on a pale blue-grey canvas, the same cobalt glaze (a little brighter), white top rims, navy shadows. |

The **topbar, `.btn-ceramic` and `.nav-item.active` stay cobalt in both themes.** Only canvas, panels, cards, wells and text flip. This is deliberate: the glaze is the brand, and it MUST NOT be replaced by a white or grey button style in light mode.

### 1.2 Tokens

All tokens are declared on `:root, :root[data-theme="dark"]` (*Night Kiln*; also the fallback when no theme is set) and overridden on `:root[data-theme="light"]` (*Daylight Washi*). New CSS MUST use these variables. It MUST NOT hard-code a colour that a token already covers, and a new colour that has to differ between themes MUST become a new token declared in **both** blocks.

Tokens that are the same in both themes (`--gold-lacquer`, `--gold-lacquer-hi`, `--topbar-h`) live in a separate plain `:root { … }` block. Keep them out of the theme blocks: `:root[data-theme="dark"]` is more specific than `:root`, so a media query could not override them there.

#### Surfaces (canvas → panel → surface; wells sink below)

| Token | Night Kiln | Daylight Washi | Used by |
|---|---|---|---|
| `--bg-canvas` | `#090e17` | `#eef3f9` | `html`, `body` |
| `--bg-panel` | `#0e1624` | `#f7faff` | `.sidebar` |
| `--bg-surface` | `#131f33` | `#ffffff` | `.card` (and therefore `.modal-card`) |
| `--bg-well` | `#0b121e` | `#e4ecf5` | `input`, `select`, `.btn-subtle`, `.sidebar-footer`, `.container-tile`, `.stat-item`, `.uri-preview-box` |

A **well** is a recessed surface: things you type into, values you read, and secondary buttons. Raised content sits on `--bg-surface`. Do not put a well inside a well.

#### Glaze (raised cobalt)

| Token | Night Kiln | Daylight Washi | Role |
|---|---|---|---|
| `--glaze-top` | `#1e4b8f` | `#2659a3` | Top stop of every glaze gradient |
| `--glaze-mid` | `#15376b` | `#1b4482` | Topbar top stop; hover bottom stop |
| `--glaze-bot` | `#0d2246` | `#123161` | Bottom stop |
| `--glaze-hover` | `#2558a6` | `#2d66b8` | Hover top stop on `.btn-ceramic` |

Glaze is always a vertical `linear-gradient(180deg, top 0%, bot 100%)`. Raised glaze (primary buttons) also gets a **specular glint**: a `radial-gradient` at `15–20% 0%` of pale blue (`rgba(150–190, 198–224, 255, 0.2–0.3)`) fading to transparent at 55%, layered over the linear gradient.

#### Rims (edges and bevels)

| Token | Night Kiln | Daylight Washi | Role |
|---|---|---|---|
| `--rim-top` | `rgba(168, 206, 255, 0.34)` | `rgba(255, 255, 255, 0.75)` | Top specular bevel (`inset 0 1px 0`) |
| `--rim-side` | `rgba(92, 146, 224, 0.24)` | `rgba(27, 68, 130, 0.22)` | Default 1px border on every surface, table row rule, dividers |
| `--rim-bot` | `rgba(3, 8, 18, 0.85)` | `rgba(15, 34, 66, 0.28)` | Declared for lower-edge shading; **not used by any rule yet** |
| `--rim-hover` | `#5b9cf0` (azure) | `#2563eb` | Hover and selected border, active nav, `.command-drawer`, drop targets |

#### Shadows

| Token | Role |
|---|---|
| `--shadow-tile` | Cards and stat tiles: two navy drop shadows plus the `--rim-top` inset bevel (dark adds a faint left inset `rgba(168,206,255,0.12)`; light uses a fixed `rgba(255,255,255,0.9)` top inset). |
| `--shadow-btn` | Resting button: soft drop shadow plus a 1px top inset highlight. |
| `--shadow-btn-pressed` | `:active` button: inset 2px shadow (pressed into the kiln floor) plus a 1px lower highlight. |

#### Text and signal colours

| Token | Night Kiln | Daylight Washi | Use |
|---|---|---|---|
| `--text-primary` | `#edf3fc` | `#0f1d33` | Body, headings, table cells |
| `--text-secondary` | `#9bb0cc` | `#435775` | `.muted`, field labels, nav items, sidebar footer |
| `--text-muted` | `#6f85a3` | `#56698a` | `th`, `.pane-title`, `.palette-heading`, `dt`, meta lines, `::placeholder` |
| `--accent` | `#68a8f8` | `#1b4c96` | Links, `.uri-preview-box`, `.link-button:hover` |
| `--gold` | `#e4ba6a` | `#a6741e` | 2FA badge dot on light surfaces (see §2.4) |
| `--ok` | `#34d399` | `#0f7651` | `.pill-ok` |
| `--warn` | `#fbbf24` | `#b45309` | `.pill-sleep` |
| `--danger` | `#f87171` | `#b91c1c` | `.pill-fail`, `.btn-danger`, `.form-error`, `.notice`, `.problem-list` |

Text hierarchy: **primary** for content, **secondary** for supporting copy and labels, **muted** for column headers and metadata only. Every text token MUST reach 4.5:1 on both `--bg-surface` and `--bg-well` in both themes. Light `--text-muted` was darkened from `#647996` to `#56698a` for this (4.66:1 on the well). Check a new text token against both surfaces before adding it.

Text on glaze is a fixed near-white (`#f0f6ff` on buttons, `#edf3fc` on the topbar, `#f4f8ff` on the wordmark and active nav) in **both** themes, because glaze stays dark. Never put theme text tokens on glaze.

#### Fonts

| Token | Stack |
|---|---|
| `--font-sans` | `"Plus Jakarta Sans", ui-sans-serif, system-ui, -apple-system, sans-serif` |
| `--font-mono` | `"JetBrains Mono", ui-monospace, SFMono-Regular, Menlo, monospace` |

### 1.3 Zero-flash theme boot (`kintsugi_theme`)

`BaseHead.astro` is in the `<head>` of every page, and it runs this **before first paint**:

```html
<script is:inline>
  (() => {
    let saved = null;
    try { saved = localStorage.getItem('kintsugi_theme'); } catch {}
    const prefersDark = window.matchMedia('(prefers-color-scheme: dark)').matches;
    document.documentElement.dataset.theme = saved || (prefersDark ? 'dark' : 'light');
  })();
</script>
```

Contract:

1. **Every page MUST render `<BaseHead>` inside `<head>`**, including standalone pages (`login.astro`, `invite.astro`). Do not import `global.css` or set `data-theme` any other way.
2. The script MUST stay `is:inline` (not bundled, not deferred) and synchronous. A bundled module runs after paint and flashes the wrong theme.
3. Storage key: **`kintsugi_theme`**, values **`"dark"` | `"light"`**. `lib/theme.ts` (`STORAGE_KEY`) MUST use the same key.
4. Precedence: saved choice → OS `prefers-color-scheme` → dark (the `:root` block). Every `localStorage` access is wrapped in `try`, so private mode falls back to the OS setting and never throws.
5. The toggle is a `<button id="theme-toggle" class="btn-ceramic">`, wired with `bindThemeToggle()` (by `initShell()` on shell pages, by the page script on auth pages). Its label names the theme you would switch **to**: `☀ Light` while dark, `☾ Dark` while light. The static markup says `☀ Light`, and `syncLabel()` corrects it on load.
6. Theme-dependent styling MUST come from tokens or `:root[data-theme="light"] …` selectors. Never use `@media (prefers-color-scheme)` in component CSS, because it ignores the user's saved choice.

---

## 2. Tactile surface physics

### 2.1 Radius scale

| Radius | Elements |
|---|---|
| `8px` | **Controls and small wells:** `.btn-ceramic`, `input`, `select`, `.nav-item`, `pre`, `.uri-preview-box`, `.stat-item`, `.fieldset`, `.code-pane`, `.label-table`, `.totp-qr` |
| `10px` | **Nested panels:** `.container-tile`, `.sidebar-footer`, `.composer-palette` |
| `12px` | **Top-level surfaces:** `.card`, `.stat-tile`, `.ceramic-dialog` |
| `6px` | List rows inside a panel: `.palette-item`, `.card-picker li` |
| `4px` | `.notice` (left-rule callout) |
| `999px` | Pills and chips only: `.badge`, `.pill`, `.chip` |

Rule: **controls are 8px, the surfaces that hold them are 12px**, and anything nested between the two is 10px. A new component MUST pick from this scale. Do not add 14px, 16px or other radii.

### 2.2 Surface recipes

**`.card`: raised, static surface**

```css
background: var(--bg-surface);
border: 1px solid var(--rim-side);
border-radius: 12px;
padding: 1.1rem 1.2rem;
box-shadow: var(--shadow-tile);   /* includes the inset 0 1px 0 var(--rim-top) bevel */
```

- Cards do **not** react to hover. A whole-card hover lift implies the card is clickable. If it is, make it a `<a>` or `<button>` and lift it on hover (`translateY(-1.5px)`, border `var(--rim-hover)`).
- A card that needs emphasis switches its border to `var(--rim-hover)` (as `.command-drawer` does). Do not use colour fills or glows.
- Sibling cards MUST sit in a gap container (`.stack-col`, `.content-split`, `.sub-split`, `.builder-split`). They must never be bare siblings in `<main>`. `.stack-col` is a `minmax(0, 1fr)` grid, so a wide table scrolls inside its `.table-wrap` instead of widening the column.

**`.stat-tile`, `.stat-row` and `.stat-attention`: summary cards (Overview)**

- Drawn by `lib/summary-cards.ts` in the style each user picks: *Quiet*, *Meters* (default) or *Grouped*.
- **Colour means attention.** `ok` and `neutral` cards are plain: `--bg-surface`, `--rim-side`, `12px` radius, `--shadow-tile`. `warn` and `fail` tint the background (7% of `--warn` or `--danger`) and the border (45%), and colour the value.
- **Colour is never the only sign.** `warn` adds a diamond and *Check*, `fail` a square and *Act on this*.
- `.stat-meter` (8px) is decorative and `aria-hidden`: the value and detail say the same in words. Only values with a limit get one. Up to 20 items draw as segments, more as one split bar.
- `.stat-tile`, `.stat-row` and each attention item are `<button>`s (`data-open-card`) that open the card's details in the shared dialog. They hold spans, not divs. Hover changes the border on tiles and underlines rows.
- `.hud` (`scripts/hud.ts`) makes the summary fill the screen at `z-index: 55`. Tiles scale with `--hud-scale`, from about 0.8 to 3; below that they keep normal size and the grid scrolls. `#hud-alerts` lists changes, coloured by tone and timed. A tile that just changed has a 2px outline.
- `.stat-subject` is the one thing behind a value (*Busiest*, the container, its figure). The name is a `code` chip on `--bg-well`. It shortens with … and has the full name in its `title`, so a long name never widens the card.
- They don't react to hover, because they aren't clickable.
- Inner text is left-aligned: `.stat-label` (0.8rem/600), `.stat-value` (1.6rem/800, `tabular-nums`; 1.4rem at ≤640px, 1.15rem in a row), `.stat-detail` (0.78rem).

**`.btn-ceramic`: raised glaze control (primary action)**

| State | Treatment |
|---|---|
| Rest | `border-radius: 8px`; `padding: 0.42rem 0.78rem`; font 0.81rem/600; text `#f0f6ff`; `border: 1px solid rgba(140,188,250,0.36)`; glint `radial-gradient(120% 85% at 20% 0%, rgba(168,210,255,0.24) …)` over the glaze gradient; `box-shadow: var(--shadow-btn)` (contains the **top specular bevel** `inset 0 1px 0`). |
| `:hover` | Border becomes **`var(--rim-hover)`** (`#5b9cf0` azure in *Night Kiln*, `#2563eb` in *Daylight Washi*), the gradient brightens to `--glaze-hover → --glaze-mid`, and the glint rises to 0.3 alpha. No lift. |
| `:active` | **Press detent:** `transform: translateY(1.5px)` and `box-shadow: var(--shadow-btn-pressed)`. Transition `transform 0.1s ease`. |
| `:disabled` | `opacity: 0.5; cursor: not-allowed; filter: grayscale(0.4)`. |

Physics in one line: **tiles lift on hover (−1.5px), buttons press on click (+1.5px).** Never swap the two directions, and never animate other properties (scale, glow, colour pulses).

**`.btn-ceramic.btn-subtle`: secondary action (sunk into a well)**

- `background: var(--bg-well)`, `color: var(--text-primary)`, `border-color: var(--rim-side)`. It keeps the 8px radius, the `--shadow-btn` bevel and the `:active` press detent.
- Hover: border becomes `var(--rim-hover)`. The background does **not** change (current CSS), so the rim is the only hover signal.
- Use it for Cancel, Close, ✕, filters that are not selected, back links (`← Library`), Copy, and every second-tier action. Each `.btn-row` gets **at most one** plain `.btn-ceramic` primary. The composer and block editor headers currently show two (`Save draft` and `Publish`); when both are visible, `Publish` takes the primary and `Save draft` becomes subtle.

**Destructive actions (`.btn-danger`)**

- Write destructive buttons as **`btn-ceramic btn-subtle btn-danger`**. `.btn-ceramic.btn-danger` puts red text on a well, with a 45% `--danger` border. On hover the border becomes full `--danger` and the well takes a 10% red tint, never the azure rim:
  - *Night Kiln*: `#f87171` on `#0b121e` = **6.78:1** ✓
  - *Daylight Washi*: `#b91c1c` on `#e4ecf5` = **5.43:1** ✓
- Red text on cobalt glaze fails in both themes (light: **1.07–1.98:1**, dark: 3.09:1). It is forbidden. `.btn-ceramic.btn-danger` sets its own well background, so the rule holds even if `btn-subtle` is forgotten.
- Destructive actions are never the primary button of a row. Before anything irreversible, confirm through the shared `<dialog>` (§5.2) with `openConfirmModal({ …, danger: true })`. This styles the dialog's submit button as destructive, and `cleanup()` removes that styling again. Users & Access Delete does this, together with the authenticator re-prompt.
- Do not create a filled red ("vermilion glaze") button.

**Inputs (`input`, `select`, `textarea`)**: well background, `--rim-side` border, 8px radius, `padding: 0.42rem 0.68rem`, 0.81rem (16px on phones, which stops iOS zooming in). `textarea` adds `line-height: 1.45; resize: vertical`. `input.mono` / `textarea.mono` switch to JetBrains Mono. `select` has `max-width: 100%`, and `.field` is a `minmax(0, 1fr)` grid, so long option text cannot widen the page. Placeholders use `--text-muted`.

**Focus**: every `a`, `button`, `input`, `select`, `textarea`, `summary` and `[tabindex]` shows `outline: 2px solid var(--rim-hover); outline-offset: 2px` on `:focus-visible`. Inside `.topbar` the ring is `#a9cdfc`, because the topbar is glaze in both themes. Do not remove outlines or replace them with glows.

**Tables**: `th` is 0.74rem/700 uppercase with 0.04em tracking in `--text-muted`. Every row has a `1px solid var(--rim-side)` rule except the last. Numeric columns use `th.num` / `td.num` (right-aligned, `tabular-nums`, `nowrap`). Long identifiers use `.wrap-cell`. Every `<table>` MUST be wrapped in `.table-wrap`.

### 2.3 Anti-patterns (MUST NOT)

1. **No corner cracks or fracture decorations on cards, tiles, buttons, pills or inputs.** That covers pseudo-elements (`::before` / `::after`), SVG overlays, background images and border-image tricks that draw cracks, chips, seams or gold corners. *Current:* the only pseudo-elements in `global.css` are the status dots on `.badge-2fa::before` and `.badge-2fa-off::before`, and that is the full allowance.
2. **No gold on general UI.** Gold lacquer belongs to the Kintsugi emblem's seam, the 2FA dot, and a deliberate **structural divider** (one hairline at most, between major regions, e.g. a future Settings section break). No gold borders, gold text, gold hover rims or gold buttons. Hover and selection always use `--rim-hover` (azure).
3. **No `window.prompt()`, `window.alert()` or `window.confirm()`.** Use the shared `#kintsugi-modal` (§5.2). A codebase search today finds none. Keep it that way.
4. **No hard-coded theme colours** in component CSS when a token exists. The exceptions are deliberate: fixed light-on-glaze colours inside `.topbar` and `.btn-ceramic`, which are glaze in both themes, and `pre`, which stays dark in both themes so it reads as a terminal.
5. **No new shadow recipes.** Use `--shadow-tile`, `--shadow-btn` or `--shadow-btn-pressed`. The dialog's `0 24px 48px -12px` is the single exception for floating layers.
6. **No glassmorphism on content.** `backdrop-filter: blur()` is limited to overlays: `.drawer-backdrop` (3px) and `.ceramic-dialog::backdrop` (4px).
7. **No undefined tokens.** Every `var(--x)` must name a token declared for both themes.
8. **No inline `style=""`** for layout. Add a named helper next to the others in the "Layout helpers" section of `global.css`.

### 2.4 Gold lacquer palette

| Where | Value | Status |
|---|---|---|
| `--gold-lacquer` / `--gold-lacquer-hi` | `#d8a85a` / `#e8c57e` | Theme-independent tokens. The 2FA dot on the topbar (`-hi` fill, base-colour glow), and any structural divider. The vector emblem draws its seam with the same two stops. |
| `--gold` (*Night Kiln*) | `#e4ba6a` | Themed token. 2FA dot on non-topbar surfaces. |
| `--gold` (*Daylight Washi*) | `#a6741e` | Same, darkened for contrast on light surfaces. |
| `favicon.ico` seam (sampled) | ≈ `#CE9D51`–`#D2A95C` | The older raster mark, still the browser-tab icon (§3.1). |

---

## 3. Brandmark, wordmark and header chrome

### 3.1 `KintsugiLogo.astro`

Props: `size = 32`, `showWordmark = true`, `badgeText?`, `href?`. It renders:

```html
<div class="brand">                                  <!-- inline-flex, centred, gap 0.9rem (0.5rem ≤640px) -->
  <a href="/" class="brand-lockup">                  <!-- <span> when no href; inline-flex, gap 0.6rem -->
    <svg class="brand-emblem" viewBox="0 0 32 32" aria-hidden="true">…</svg>
    <span class="brand-wordmark">KINTSUGI</span>     <!-- 800, 1.05rem, +0.08em, --text-primary (#f4f8ff on .topbar) -->
  </a>
  <span id="twofa-status-badge" class="badge badge-2fa">2FA Enforced</span>   <!-- only if badgeText; outside the link -->
</div>
```

The app header passes `href="/"`, so only the lockup links home. Do not wrap `<KintsugiLogo>` in another `<a>`.

**Emblem geometry** (inline SVG, 32×32 viewBox): a ceramic tile, rounded rect `x=1 y=1 w=30 h=30 rx=6`, used as a clip path.

- **Upper-left shard:** frosted slate, `#c3d0e8 → #8ea2c9 → #5d76a8`, with a white radial glare at the top-left.
- **Lower-right shard:** deep cobalt-navy, `#2a4f9c → #0d2370 → #05072e`.
- **Fault line:** a diagonal gold seam (`M23 1 L18.5 9.5 L13.5 14.5 L10 21.5 L4.5 31`, stroke 1.7) joins the two shards and runs from edge to edge.
- **Branch:** one thinner seam (`M13.5 14.5 L21.5 20 L31 23`, stroke 1.1) runs into the navy shard.
- **Seam colour:** both seams are stroked with a `#e8c57e → #d8a85a` gradient (the lacquer tokens).
- **Rim:** an inner rim stroke of white at 18% opacity gives the top bevel.

Gradient ids carry a per-instance suffix, so two emblems on one page don't collide. Rules:

- The emblem is decorative (`aria-hidden`). The wordmark text is the accessible name. With `showWordmark={false}` the lockup gets `aria-label="Kintsugi"`.
- `flex-shrink: 0`. It never squashes in a tight header. It keeps `.brand-emblem`'s `drop-shadow(0 2px 5px rgba(0,0,0,0.45))`.
- It is sharp at any size. 32px is the standard in the header and auth cards, and it still reads at 16px.
- Do not recolour, rotate or crop the emblem, and do not put it on gold or vermilion. It sits on cobalt glaze (topbar) or on `--bg-surface` (auth cards).
- `public/favicon.ico` (the browser-tab icon) is still the older raster mark: a glossy cobalt tile with a branching seam. Regenerating it from the SVG is a separate brand decision.

### 3.2 Wordmark

- The portal name (Settings → Branding, default `Kintsugi`) stored as typed and shown in capitals by `text-transform: uppercase`, `--font-sans` 800, 1.05rem, `letter-spacing: 0.08em`. `lib/branding.ts` caches it in `localStorage.kintsugi_brand_name`; inline scripts in `BaseHead` (tab title) and `KintsugiLogo` (wordmark) apply the cache before first paint.
- A custom name is never cut off; it wraps at spaces (`overflow-wrap: anywhere` only as a last resort). `.topbar-left`, `.brand` and `.brand-lockup` have `min-width: 0` so the name gets the free space; the emblem, status pill and header controls are `flex: none`.
- On sign-in cards (`.auth-page-head`) the status pill wraps below a long name.
- Phones (≤640px): the header wordmark is 0.7rem with tighter gaps (up to three lines fit in `--topbar-h`), and the theme toggle shows only its icon (`.theme-label` hidden; the button keeps its `aria-label`). Checked with 32-character names: whole words stay intact down to 360px.
- Colour MUST contrast with whatever is behind it. The default is `var(--text-primary)` (on a light auth card, `#0f1d33` on white = 16.9:1). `.topbar .brand-wordmark` is `#f4f8ff`, because the topbar is glaze in both themes.

### 3.3 Spacing and alignment: emblem → wordmark → status pill

| Gap | Rule |
|---|---|
| Emblem ↔ wordmark | `0.6rem` (≈10px), the `.brand-lockup` gap. Treat the two as one lockup. |
| Wordmark ↔ status pill | **`0.9rem`** (≈14px), the `.brand` gap. It is clearly wider than the lockup gap, so the pill reads as a separate status indicator and not as part of the name. |
| Vertical | Emblem (32px), wordmark (25px line box) and pill (26px) are centred on one axis by `align-items: center`. Pill text stays on **one line** (`.badge` has `white-space: nowrap`). |
| Link scope | `a.brand-lockup` wraps only the emblem and wordmark. The status pill is not navigation and sits outside the link. |
| Narrow screens | ≤640px: the topbar 2FA pill shrinks to its status dot (`font-size: 0`; the text stays for screen readers), and the `.brand` gap drops to `0.5rem`. The pill never wraps, and the topbar stays at `--topbar-h`. |

### 3.4 Status pills in the header

`.badge` base: pill radius, 0.73rem/600, `padding: 0.2rem 0.6rem`, gap 0.35rem, `nowrap`. Badges are token-based everywhere except on the topbar:

| Class | Meaning | On cards and auth pages (token-based) | On `.topbar` (fixed, both themes) | Set by |
|---|---|---|---|---|
| `.badge.badge-2fa` | **2FA Enforced** | `--bg-well` fill, `--text-secondary` text, `--rim-side` border, 6px `--gold` dot | `rgba(15,32,62,0.75)` fill, `#a9cdfc` text (9.9:1), `rgba(132,180,245,0.32)` border, `--gold-lacquer-hi` dot | Default markup |
| `.badge-2fa-off` | **2FA Off (Dev Bypass)** | 12% `--danger` fill, `--danger` text, 45% `--danger` border and dot | `rgba(127,29,29,0.78)` fill, `#fecaca` text, `#f87171` dot | `lib/shell.ts` `renderIdentity()` (from `/me`); `scripts/login.ts` (from auth config) |
| `.badge.badge-sample` | *Sample data* | Base badge with a dashed border, 0.68rem | n/a | `SampleBadge.astro` |

### 3.5 `/login` and `/invite` header

```html
<main class="auth-page">              <!-- max-width 460px, margin 8vh auto, 0 1rem gutter -->
  <div class="card">
    <div class="auth-page-head">      <!-- flex, space-between, align center, margin-bottom 0.85rem -->
      <KintsugiLogo size={32} showWordmark badgeText="2FA Enforced" />   <!-- /invite: no badge -->
      <button id="theme-toggle" class="btn-ceramic">☀ Light</button>
    </div>
```

The lockup sits left and the theme toggle right, both vertically centred. In both themes the wordmark and pill MUST pass §3.2 and §3.3. The login submit is `.btn-ceramic.btn-block` (full width, `padding: 0.6rem`). Dev-only hints go in `.auth-footnote`, under a `--rim-side` top border.

---

## 4. Typography and semantic status tokens

### 4.1 Font pairing

- Loaded once in `BaseHead.astro` from Google Fonts: **Plus Jakarta Sans** 500/600/700/800 and **JetBrains Mono** 500/700, `display=swap`, with `preconnect`. Do not add weights or families without updating that URL.
- **Plus Jakarta Sans (`--font-sans`)** covers all UI: body (`line-height: 1.5`, antialiased), headings, labels, buttons and nav.
- **JetBrains Mono (`--font-mono`) with `font-variant-numeric: tabular-nums`** covers metrics, filesystem and vault paths, Git revisions and SHAs, image refs, slugs, TOTP fields, timestamps in tables, URIs and CLI snippets. Apply it with `<code>`, `<pre>` or `.mono` (all three get both properties). Examples in use: `#operator-badge.mono`, `#totp.mono`, `#f-slug.mono`, `.container-tile-name`, `#connect-snippet` (a `pre`).
- Numbers outside mono (stat values, `td.num`, `.stat-item dd`) MUST still set `font-variant-numeric: tabular-nums`, so the digits line up when they refresh.

### 4.2 Type scale (in use; new UI picks from it)

| Role | Size / weight | Class or element |
|---|---|---|
| Stat value | 1.75rem / 800 (1.4rem ≤640px) | `.stat-value` |
| Auth title | 1.1rem | `.auth-title` |
| Wordmark | 1.05rem / 800, +0.08em | `.brand-wordmark` |
| Drawer heading | 0.96rem | `.command-drawer-head h3` |
| Section heading | 0.92rem / 700, +0.02em | `.section-heading` (flex row: title left, actions right) |
| Nav, table body | 0.86rem / 600 · 0.86rem | `.nav-item` · `table` |
| Pane title | 0.85rem uppercase, +0.04em, muted | `.pane-title` |
| Muted copy | 0.83rem, secondary | `.muted` |
| Button, input | 0.81rem / 600 | `.btn-ceramic`, `input`, `select` |
| Table header, pill | 0.74rem / 700 | `th`, `.pill` |
| Meta, detail heading | 0.72rem | `.meta`, `.detail-section h4`, `.palette-heading`, `dt` |

Headings use `.section-heading` and do not rely on browser defaults. `h2` / `h3` / `h4` take whatever size that class gives them.

### 4.3 Status tones

There are two parallel vocabularies, and both map from the same `Tone` (`'ok' | 'warn' | 'fail' | 'neutral'`):

| Tone | Pill (`lib/status.ts` `pill()`) | Stat tile (`lib/dashboard.ts`) | Meaning |
|---|---|---|---|
| `ok` | `.pill.pill-ok`: 14% `#34d399` fill, `--ok` text, 30% border | plain `.stat-tile` | Healthy, passing, aligned, active |
| `warn` | `.pill.pill-sleep`: 14% `#fbbf24` fill, `--warn` text | `.stat-tile.tone-warn` | Drift, starting, sleeping, restarting |
| `fail` | `.pill.pill-fail`: 14% `#f87171` fill, `--danger` text | `.stat-tile.tone-fail` | Violation, unhealthy, non-zero exit, disabled |
| `neutral` | `.pill` (`--rim-side` border only) | plain `.stat-tile` | Informational, clean stop |

Rules:

- **Never pick a pill class by hand for a domain state.** Add or reuse a `*Tone()` mapper in `lib/status.ts` (`containerTone`, `findingTone`, `alignmentTone`, `auditActionTone`, …), so the same state always looks the same on every page.
- Pills carry a word, never colour alone (`Active`, `3 Drift`, `exited (137)`).
- Pills do not wrap (`white-space: nowrap`). Use them for status and not for actions. Filter toggles are buttons (`data-policy-filter`): the selected one is plain `.btn-ceramic`, the others `.btn-subtle`.
- *Daylight Washi* text on a white card: `--ok` 5.63:1, `--warn` 5.02:1, `--danger` 6.47:1 (all pass AA).
- Pill fills and borders are derived from the tone token: `color-mix(in srgb, var(--ok) 14%, transparent)` for the fill and 30% for the border. They follow the theme automatically. Do not hard-code rgba fills.

### 4.4 Container icons (Overview *Platform Containers*)

`scripts/overview.ts` `containerIcon()` renders each watched container as `a.container-icon` whose click opens that container's Details modal in place. Its link, `/containers?container=<name>`, is for a new tab: that page opens the same modal and then drops the parameter.

| Part | Driven by | Look |
|---|---|---|
| Dot fill, letter, inner border | `containerTone()` → `.tone-ok/warn/fail` (neutral = `--text-muted`) | 18% tone over `--bg-well`, tone-coloured initial, 70% tone border |
| Outer ring | `health` → `.health-healthy/unhealthy/starting/none` | `--ok` / `--danger` / `--warn` / `--rim-side`, separated from the dot by a 2px gap in the surface colour |
| Stopped (`exited`, `dead`) | `.is-stopped` | Hollow dot with a dashed border, so "not running" reads before the colour |
| Name | — | JetBrains Mono 0.68rem, centred, up to two lines, broken at hyphens first |

- Icons are ordered by `byContainerUrgency()`: failing, then warning, then cleanly stopped, then healthy, so problems lead the grid at any size.
- The icon's `aria-label` and `title` are `<name>: <containerLabel()>`, so colour is never the only signal.
- Above `CONTAINER_ICON_LIMIT` (20, `lib/status.ts`) the panel shows `containerSummary()` (`22 running · 1 unhealthy · 1 stopped`) in `#watched-containers-summary`, plus icons only for containers whose tone is not `ok`.

---

## 5. Shell, modals and responsive rules

### 5.1 `ControlTowerLayout.astro` shell

Every signed-in page renders `<ControlTowerLayout title activePage>` and puts its content in the slot. `initShell()` (`lib/shell.ts`) is the only script that wires the shell. Page scripts render only their own content.

```text
header.topbar                 sticky top:0, z 40, height var(--topbar-h), glaze gradient (--glaze-mid → --glaze-bot), --rim-top bevel
  .topbar-left                #mobile-menu-btn.mobile-only (☰) · KintsugiLogo href="/" (§3.1)
  .topbar-right               #env-filter (options from Settings → Environments; moves to #sidebar-controls ≤640px) · #vscode-root-btn.hide-mobile
                              (Local Path; host OS lives in its pop-up) · #theme-toggle · #logout-btn (↪)
#drawer-backdrop.drawer-backdrop   fixed, z 45, rgba(3,7,16,0.68) + blur(3px); .open shows it
.app-shell                    grid 230px | minmax(0,1fr) (minmax(0,1fr) ≤920px); min-height calc(100vh − var(--topbar-h))
  aside#app-sidebar.sidebar   --bg-panel
    .sidebar-top              #sidebar-controls (empty and hidden except on phones) · nav.nav-list > a.nav-item(.active)
                              (last: ⚙ Settings, for every role; its tabs are filtered by role)
    .sidebar-footer           Active Session, #operator-badge.mono
  main.workspace              max-width 1440px, padding 1.35rem 1.5rem 3rem
    .workspace-content · SiteFooter   content grows (flex) so the footer sits at the window bottom on short pages
    section#connect-panel.card.command-drawer [hidden]   CLI snippet drawer (lib/drawer.ts)
    <slot />
dialog#kintsugi-modal.ceramic-dialog   shared modal (§5.2)
```

Shell contracts:

- **Topbar** height is fixed by `--topbar-h`: 57px, or 61px at ≤640px so 44px touch targets fit. `.app-shell` `min-height` and the drawer's `top` read the same token, so they can't drift apart. Never let topbar content set its height: add controls only if they fit, otherwise move them to the drawer. Controls inside the topbar use the dark-glaze `select` override (`.topbar select`).
- **Header controls on phones**: at ≤640px, `lib/shell.ts` moves `#env-filter` into `#sidebar-controls` and puts it back when the screen widens. It is the same element, so its value and listeners stay. A new header control that doesn't fit at 360px follows the same pattern.
- **Sidebar nav**: each item is a `<a class="nav-item">` with a single-glyph prefix (`⌂ ☸ ▤ ◈ ⚷ ❐ ⚙`). Active = glaze gradient, `--rim-hover` border, `--shadow-btn`. Hover = 16% cobalt tint and `--rim-side` border. A new page adds an `ActivePage` member and a `navItems` entry. Role-gated items start `hidden` and are revealed by `renderIdentity()`. The server enforces access regardless.
- **`[hidden]` always wins** (`display: none !important`). Toggle visibility with the `hidden` attribute and never with inline `display`.
- **Drawer (≤920px)**: the sidebar becomes `position: fixed`, 250px wide, `translateX(-105%)`. `#mobile-menu-btn` toggles `.open` on both `#app-sidebar` and `#drawer-backdrop`, and a click on the backdrop closes both. A future close-on-navigate or Escape handler must clear both classes together.
- **Mobile dock (≤640px)**: fixed bottom bar with `z-index: 38` (under the drawer), `padding-bottom: calc(0.6rem + env(safe-area-inset-bottom))`. `.workspace` reserves `6.75rem` of bottom padding so the dock never covers content. Under Roadmap Item 2, `Logs CLI` goes away, so the dock MUST keep working with a single row.

### 5.2 Native `<dialog class="ceramic-dialog">` conventions

The single shared modal is in the layout:

```html
<dialog id="kintsugi-modal" class="ceramic-dialog" aria-labelledby="modal-title">
  <form method="dialog" id="modal-form" class="card modal-card">          <!-- 460px; add .wide for 760px -->
    <div class="section-heading"><span id="modal-title"></span>
      <button type="button" id="modal-cancel-x" class="btn-ceramic btn-subtle" aria-label="Close">✕</button></div>
    <p id="modal-desc" class="muted intro"></p>
    <div id="modal-fields" class="modal-fields"></div>
    <div class="btn-row modal-actions">                                    <!-- right-aligned -->
      <button type="button" id="modal-cancel-btn" class="btn-ceramic btn-subtle">Cancel</button>
      <button type="submit" id="modal-submit-btn" class="btn-ceramic">Confirm</button></div>
  </form>
</dialog>
```

Rules (as `lib/modal.ts` and `lib/dashboard.ts` implement them):

1. **Every prompt, confirm, notice and form-in-a-popup goes through this dialog**, opened with `dialog.showModal()` (focus trap, top layer, `::backdrop`). `window.prompt/alert/confirm` are banned (§2.3). Do not add more `<dialog>` elements to pages. Reuse `#kintsugi-modal` through a `lib/modal.ts` helper that returns a `Promise`.
2. Get the elements from `getModalElements()`. Set the title, description, submit label and `fieldsEl` content. Then, in **`cleanup()`**: clear `fieldsEl`, remove any `.wide`, null out `form.onsubmit`, `cancelBtn.onclick`, `closeXBtn.onclick` and `dialog.oncancel`, call `dialog.close()`, and resolve.
3. **Escape** goes through `dialog.oncancel` with `e.preventDefault()` and then `cleanup(cancelled)`. ✕, Cancel and Escape behave identically.
4. Focus the first field after `showModal()` (`pathInput.focus(); pathInput.select()`).
5. Fields use the `.field` pattern (`<label class="field"><span class="muted">Label</span><input …></label>`). Show errors inside the dialog (`.form-error` / `.problem-list`). Never close the dialog to report an error.
6. Secret input (e.g. `openSecretRotateModal`) is **write-only**: wipe the value from the DOM in `cleanup()`.
7. Sizes: `.modal-card` is `min(460px, 92vw)`. `.modal-card.wide` is `min(760px, 94vw)` with `max-height: 90vh; overflow-y: auto`. The surface is a `.card` (12px radius, `--shadow-tile`). The dialog adds `0 24px 48px -12px` lift and a `rgba(4,9,18,0.72)` + `blur(4px)` backdrop.
8. Action order: Cancel (subtle) **left of** the primary submit. A destructive dialog labels its submit with the verb (`Delete user`) and does not use a generic `Confirm`.

### 5.3 Breakpoints

| Width | What changes (current CSS) |
|---|---|
| ≤1120px | `.content-split` → 1 column |
| ≥1281px | Template builder: `#panel-output` beside the Template and Inputs tabs (`.ws-body.docked`), when *Output beside* is pressed |
| ≤640px, or a touch screen | Template builder: the text is in text areas (`.frame-fields`) instead of Monaco, with a block's actions behind ⋯ (44px) |
| ≤1100px | `.builder-split.even`, `.composer` → 1 column; the block palette becomes a sheet opened by *Add block* (`#palette-dialog`, `showModal()`), so nothing needs dragging |
| ≤920px | `.app-shell` → 1 column; sidebar becomes the slide-over drawer; `.mobile-only` shows (`inline-flex`); `.hide-mobile` hides; `.sub-split` → 1 column |
| ≤900px | `.builder-split` → 1 column |
| **≤640px** (phone) | `--topbar-h` 61px; 2FA pill shrinks to its dot; `#env-filter` moves to the drawer; controls ≥ 44px; inputs 16px; dialog becomes a full-screen sheet; `.workspace` padding `1rem 0.9rem` + 2rem and the safe-area inset at the bottom; `.summary-grid` and `.container-tiles` → 2 columns; `.stat-value` 1.4rem. There is no bottom dock (removed 2026-11-24; quick actions are a Phase 6 decision) |

New layouts MUST reuse these widths. Do not add new breakpoints.

### 5.4 Phone rules (≤640px): required for new UI (Roadmap Item 9)

1. **No horizontal page scroll** at 360–430px. Grid tracks that can hold a table, code or a long select MUST be `minmax(0, 1fr)`, never `1fr` or `auto`. Today this covers `.app-shell`, `.stack-col` and `.field`.
2. **Tables collapse into stacked cards** (implemented). Every table in a `.table-wrap` becomes one bordered well per row. `lib/shell.ts` labels each `td` from its column header (`data-label`, kept current with a MutationObserver), and the label floats in a 6.6rem left gutter, so any mix of text, pills and meta lines stays in the value column at natural width and a long label makes its line taller. Unlabelled cells (empty states with `colspan`) and cells of buttons (`td.btn-row`) use the full width. Tables show 5 rows, then a *Show more* button (`lib/phone-rows.ts`); tables with fields to edit show all. Page scripts need nothing extra; new tables just need a `<thead>`. Above 640px wide tables may scroll inside `.table-wrap`.
3. **Modals become full-screen sheets** (implemented): `.ceramic-dialog` fills `100% × 100dvh` with no radius. `.modal-card` becomes a full-height flex column, and `.modal-actions` is pinned to the bottom above `env(safe-area-inset-bottom)`.
4. **Touch targets are at least 44px high** for `.btn-ceramic`, `select`, text inputs and `.nav-item`, and at least 44px wide for icon buttons (☰, ✕, ↪ and every topbar button) (implemented). Chips and pill-as-buttons added later must meet the same rule.
5. Toolbar controls that do not fit (`#env-filter`, Local Path) fold into the drawer. The topbar holds only ☰, the lockup, the theme toggle and logout.
6. The block editor is view-only on phones (implemented: `editable()` is false at ≤640px and `#readonly-note` explains; Submit, Publish, Request changes, Delete and Hide still work). **The template builder**, **Use template**, container triage, audit inspection, template review and user administration MUST stay fully usable.
7. **Checked by `e2e/mobile.spec.ts`**: every page and Settings tab at 360 and 390px in both themes has no sideways page scroll, nothing past the screen edge outside intended scrollers (`.net-scroll`, `pre`, Monaco), and every control ≥ 44px. New pages go in its list.

---

## 6. Known visual rough edges: acceptance criteria for the Item 11 polish pass

Found by reading the code and by rendering `/login` and `/admin` with Playwright in both themes, at 1280px and at 390px. Contrast ratios are WCAG 2.x. Each item is done when its **Accept** line holds in **both** themes.

**Polish pass status (2026-11-24):**

| Status | Items |
|---|---|
| ✅ Fixed | R-01 through R-13 |
| ❎ Not a bug | R-14: `Save draft` shows only for drafts and `Publish` only for items in review, so the two are never visible together |
| ✅ Phase 6 (2026-11-24) | `favicon.ico` (16–64px), `favicon.svg` and `apple-touch-icon.png` rendered from the vector emblem (R-06). Stacked-card tables, view-only editors on phones, 44px targets for Settings tabs, view switches and name links, and `/secrets` and the block editor no longer overflow at 360px. |

**How it was verified:**

- A Playwright sweep of `/login`, `/`, `/settings`, `/containers`, `/audits`, `/templates` and `/templates/blocks/edit`, in both themes, at 1280, 390 and 360px.
- It checked for no sideways page scroll, a topbar of exactly `--topbar-h`, every control at least 44px on phones, and no pill wrapping.
- It also checked the full-screen dialog sheet and the environment filter appearing in the drawer.

The table below keeps the original findings for reference.

| ID | Area | Finding (current) | Accept when |
|---|---|---|---|
| **R-01** | Login and invite wordmark, *Daylight Washi* | `.brand-wordmark` is fixed `#f4f8ff`. On the white auth card that is **1.07:1**, and `KINTSUGI` is invisible. | Outside the topbar, the wordmark uses `var(--text-primary)` (16.9:1), e.g. `.auth-page .brand-wordmark { color: var(--text-primary) }`. The topbar keeps `#f4f8ff`. ≥ 4.5:1 in both themes. |
| **R-02** | Brandmark ↔ 2FA pill spacing (topbar and login) | Emblem→wordmark and wordmark→pill share the same `0.6rem` gap (measured ≈9–10px), so the pill reads as part of the name. In the topbar the pill also sits inside `a.home-link`, which makes it a link to `/`. | Wordmark→pill gap ≥ `0.9rem` and visibly wider than emblem→wordmark. The pill sits outside the home link. All three items stay centred on one axis. |
| **R-03** | Users & Access **Delete**, *Daylight Washi* (and *Night Kiln*) | `scripts/admin.ts:142` renders `btn-ceramic btn-danger`: red text on cobalt glaze. Light `#b91c1c` on `#2659a3`–`#123161` = **1.07–1.98:1**. Dark `#f87171` on `#1e4b8f` = **3.09:1**. | Destructive buttons render as `btn-ceramic btn-subtle btn-danger` (5.43:1 light, 6.78:1 dark). Hover keeps a red-tinted border rather than the azure rim. A lint or grep check finds no `btn-danger` without `btn-subtle`. |
| **R-04** | Phone shell overflow (390px) | `.app-shell` at ≤920px is `grid-template-columns: 1fr` (= `minmax(auto, 1fr)`), so wide tables stretch the column and **the whole page scrolls sideways**. The topbar overflows too: `#env-filter`, the theme toggle and logout fall off-screen, and the `2FA Enforced` pill wraps to two lines (43px), which makes the topbar 71px against the drawer's hard-coded `top: 56px`. | At 360/390/430px: `document.documentElement.scrollWidth === innerWidth` on every page. Topbar stays one line and ≤57px high. The pill does not wrap (dot only or hidden). `.app-shell` uses `minmax(0, 1fr)`. The drawer offset matches the real topbar height. |
| **R-05** | Badges on light surfaces | `.badge` / `.badge-2fa-off` colours are fixed for dark glaze, so they show as dark capsules on the white *Daylight Washi* login card. | Light-theme badge variants (token-based fill, text and border) are used outside the topbar, text ≥ 4.5:1, and the gold or danger dot is kept. |
| **R-06** | Emblem fidelity | The emblem is `favicon.ico` in an `<img>`, at most 48px, so it is soft on 2× displays. Gold seam values exist only inside the raster. | Vector `KintsugiLogo` (inline SVG): slate upper-left shard, cobalt-navy lower-right shard, diagonal gold fault line using `--gold-lacquer` (`#D8A85A`) / `--gold-lacquer-hi` (`#E8C57E`). Sharp at 32px @2× and readable at 16px. `favicon.ico` regenerated from it. |
| **R-07** | Card stacking on `/admin` | The three `.card` sections are bare siblings in `<main>` with no gap; their borders touch. | `admin.astro` wraps its sections in `.stack-col` (1.25rem gap), like `audits.astro` and `templates.astro`. No page has bare adjacent cards. |
| **R-08** | Unstyled `textarea` | Block editor (`#f-description`, `#f-select`) and the modal (`#modal-text`) textareas get browser defaults: white fill in *Night Kiln*, system font, square corners. | `textarea` shares the `input` rule (well, rim, 8px, `--font-sans`; `.mono` respected) and looks the same as inputs in both themes. |
| **R-09** | Undefined token | `.palette-item { background: var(--surface, transparent) }`: `--surface` does not exist. | Uses `var(--bg-surface)` or `var(--bg-well)` on purpose. No `var(--x)` references a token that is not declared in both theme blocks. |
| **R-10** | Hard-coded theme colours | `pre` (`#060b14` / `#bae6fd` in both themes), `.pill-*` fills (dark-theme rgba). | `pre` is either deliberately always dark (written down here) or tokenised. Pill fills derive from `color-mix(in srgb, var(--ok) 14%, transparent)`, etc. |
| **R-11** | Touch targets | `.btn-ceramic`, `input`, `select` and `.nav-item` measure 31–38px high, with no ≤640px override. | At ≤640px every interactive control is ≥ 44px high (and ≥ 44px wide for icon buttons ☰, ✕, ↪). |
| **R-12** | Keyboard focus | There is no `:focus-visible` style apart from `.link-button`. Focus relies on browser outlines, which are faint on glaze. | One shared `:focus-visible` ring (2px `var(--rim-hover)` with a 2px offset) on buttons, links, inputs, selects, textareas and `.nav-item`. Visible on canvas, cards, wells and glaze in both themes. |
| **R-13** | Muted text on wells, *Daylight Washi* | `--text-muted` on `--bg-well` = **3.73:1** (e.g. `.stat-item dt`, `th` inside `.label-table`). | Muted text on wells ≥ 4.5:1: use `--text-secondary`, or darken light `--text-muted` to about `#56698a` (4.66:1 on the well). |
| **R-14** | Duplicate primary buttons | Composer and block-editor headers can show `Save draft` and `Publish` both as plain `.btn-ceramic`. | At most one primary per `.btn-row`. When `Publish` is visible, `Save draft` is subtle. |

### Verification recipe (for the polish pass pull request)

1. `cd portal/ui && npm run dev`, then sign in with the dev TOTP.
2. Use Playwright (pre-installed Chromium) to screenshot `/login`, `/`, `/containers`, `/audits`, `/secrets`, `/templates`, `/templates/edit`, `/settings` with `localStorage.kintsugi_theme` set to each of `dark` and `light`, at 1280×800 and 390×844.
3. In the same run, assert R-04 (`scrollWidth`), R-11 (`getBoundingClientRect().height ≥ 44` at 390px) and the contrast pairs in R-01, R-03 and R-13.
4. Attach the before and after images to the pull request and tick the R-IDs that are fixed.

## Footer

`components/SiteFooter.astro` is on every page (shell, `/login`, `/invite`): "© 2026[–current year] Concatn8 · Kintsugi is available under the MIT License." The end year is set in the browser, so it never needs a rebuild. It stays the product name "Kintsugi" whatever the Branding name is: the licence belongs to the software. Muted 0.74rem text, centred, a `--rim-side` rule above it in the shell (none on sign-in cards).

## Platform Containers views

Data: `GET /api/v1/workloads` (`lib/workloads.ts`, Go `internal/workload`). The view (`list` · `tile` · `network`) is saved per user; tile grouping and the network peers toggle are remembered in the browser.

- **Switcher** (`.view-switch`): a segmented control in one well; the chosen segment is glazed like `.settings-tabs a.active`. `role="radiogroup"`, buttons carry `aria-checked`.
- **Privilege badge** (`.privilege-badge`): amber pill with ⚠ and a word (Docker socket, Socket proxy, Host network); the detail is in `title` and the Details modal.
- **Tiles** (`.workload-tile`): well background, 10px radius, 3px left border in the state tone. Groups and tiles sort problems first. Sparklines (`lib/sparkline.ts`) are 1.5rem tall in `--accent`: CPU from zero with a 5% floor, memory over its own range with a 5% minimum span; dashed rule until two samples exist.
- **Network map** (`.net-map`, `scripts/views/network.ts`): three columns (entrypoints → networks → containers), laid out deterministically. Column widths come from measuring labels, so names are never cut. Route edges `--accent` 70%; host-port edges dashed `--text-muted`; a route whose container shares no network with Traefik is dashed `--danger`. Containers: tone dot (hollow and dashed when stopped), `--danger` border when failing, amber border and ⚠ when privileged, 50% opacity for unwatched peers. Hover or focus dims everything not connected (`.has-focus` / `.is-lit`). Container nodes are `role="button"` with `tabindex="0"`; Enter or Space opens Details. Wide maps scroll sideways inside `.net-scroll`.

## Policy Studio (Settings → Policies)

`scripts/settings-policies.ts`. A list card (rule, checks summary, environment tag, severity pill, status pill) and an editor card that replaces it in place (`← All rules` returns).

- **Status pills:** Active (ok) · Draft (neutral) · In review (warn) · Approved, not in repo yet (warn); a retirement adds "· retire". A stale change shows the amber `⚠ Edited in repo` badge.
- **Editor:** fields in an auto-fit grid (`.policy-form`, description full width). Required keys are rows of key / constraint (`any value` · `one of` · `matches pattern`) / allowed values; the constraint type sticks even before values are typed, and saving refuses an empty list or pattern.
- **Actions** depend on status and role: Dry run (everyone) · Create/Save draft, Submit, Withdraw, Rebase (author or admin) · Approve, Request changes (admin; the note uses `openTextModal`) · Open in VSCode (approved). Destructive ones (`Propose retiring`, `Withdraw`) use `btn-subtle btn-danger`.
- **Dry run:** repository vs proposed counts as pills, newly failing and no-longer-failing resources, the failing list, scan warnings, and the exact YAML landing writes (`pre.policy-yaml`). When nothing matched, it says so rather than "nothing fails".
