// Platform Containers → Network view: a deterministic three-column SVG.
//   Entrypoints (published ports, Traefik routes) → Docker networks → containers
// Layout: containers grouped by their main network; each network sits at the
// average height of its containers, each entrypoint next to the container it
// serves; then columns are spread so nothing overlaps. No physics, no library,
// the same picture every refresh.
import { html, setHtml, type SafeHtml } from '../../lib/html';
import { containerTone } from '../../lib/status';
import { PRIVILEGE_LABEL, type Workload, type WorkloadsReport } from '../../lib/workloads';

const PEERS_KEY = 'kintsugi_network_peers';
export const savedShowPeers = (): boolean => localStorage.getItem(PEERS_KEY) !== 'hide';
export const saveShowPeers = (show: boolean): void => localStorage.setItem(PEERS_KEY, show ? 'show' : 'hide');

const ROW = 34; // vertical pitch of container rows
const ENTRY_ROW = 28; // pitch of entrypoints belonging to one container
const NODE_H = 24;
const TOP = 34; // room for column headings
const GAP = 72; // horizontal room for edges between columns
const PAD_X = 12; // text padding inside a node

interface Node {
  key: string;
  label: string;
  sub?: string;
  y: number;
  width: number;
  workload?: Workload;
}

interface Edge {
  from: string;
  to: string;
  kind: 'route' | 'port' | 'member' | 'broken';
  title?: string;
}

let measureCtx: CanvasRenderingContext2D | null = null;
function textWidth(text: string, font: string): number {
  measureCtx ??= document.createElement('canvas').getContext('2d');
  if (!measureCtx) return text.length * 7;
  measureCtx.font = font;
  return measureCtx.measureText(text).width;
}

/** Places items at their wanted y, in order, at least `gap` apart. */
function spread<T extends { y: number }>(items: T[], gap: number, top: number): void {
  items.sort((a, b) => a.y - b.y);
  let next = top;
  for (const item of items) {
    item.y = Math.max(item.y, next);
    next = item.y + gap;
  }
}

const mean = (xs: number[]) => xs.reduce((a, b) => a + b, 0) / xs.length;

export function renderNetwork(target: HTMLElement, shown: Workload[], r: WorkloadsReport, showPeers: boolean): void {
  const shownNetworks = new Set(shown.flatMap((w) => w.networks));
  const peers = showPeers ? r.peers.filter((p) => p.networks.some((n) => shownNetworks.has(n))) : [];
  const all = [...shown, ...peers];
  const nameFont = `600 12px ${getComputedStyle(document.body).getPropertyValue('--font-sans') || 'sans-serif'}`;
  const monoFont = `500 11px ${getComputedStyle(document.body).getPropertyValue('--font-mono') || 'monospace'}`;

  // Networks by size (watched members), so each container's "main" network is its biggest.
  const size = new Map(r.networks.map((n) => [n.name, n.watched]));
  const mainNetwork = (w: Workload) => [...w.networks].sort((a, b) => (size.get(b) ?? 0) - (size.get(a) ?? 0) || a.localeCompare(b))[0] ?? '';
  const order = [...new Set(all.map(mainNetwork))].sort((a, b) => (size.get(b) ?? 0) - (size.get(a) ?? 0) || a.localeCompare(b));

  // Containers: grouped by main network, watched before peers, then by name.
  const containers = [...all].sort(
    (a, b) => order.indexOf(mainNetwork(a)) - order.indexOf(mainNetwork(b)) || Number(b.watched) - Number(a.watched) || a.name.localeCompare(b.name)
  );
  // Each row is tall enough for that container's entrypoints, so they stay level with it.
  const entryCount = (w: Workload) =>
    w.watched ? w.entrypoints.filter((e) => e.kind === 'route').length + (w.entrypoints.some((e) => e.kind === 'port') ? 1 : 0) : 0;
  let rowY = TOP;
  const cNodes: Node[] = containers.map((w) => {
    const rows = Math.max(1, entryCount(w));
    const node = {
      key: `w:${w.id}`,
      label: w.name,
      // Centred in its band, so its entrypoints sit evenly above and below.
      y: rowY + ((rows - 1) * ENTRY_ROW) / 2,
      width: textWidth(w.name, nameFont) + PAD_X * 2 + 14 + (w.privileges.length ? 18 : 0),
      workload: w,
    };
    rowY += Math.max(ROW, rows * ENTRY_ROW + (ROW - ENTRY_ROW));
    return node;
  });
  const yOf = new Map(cNodes.map((n) => [n.key, n.y]));

  // Networks: at the average height of their containers.
  const nNodes: Node[] = [...shownNetworks].map((name) => {
    const members = containers.filter((w) => w.networks.includes(name));
    return {
      key: `n:${name}`,
      label: name,
      sub: `${members.length}`,
      y: mean(members.map((w) => yOf.get(`w:${w.id}`)!)),
      width: textWidth(name, monoFont) + PAD_X * 2 + 22,
    };
  });
  spread(nNodes, ROW, TOP);

  // Entrypoints: one per route host, one per container for its published ports.
  const traefik = all.find((w) => /traefik/i.test(w.image));
  const eNodes: Node[] = [];
  const edges: Edge[] = [];
  for (const w of shown) {
    const count = entryCount(w);
    let slot = 0;
    const nextY = () => yOf.get(`w:${w.id}`)! + (slot++ - (count - 1) / 2) * ENTRY_ROW;
    for (const e of w.entrypoints.filter((x) => x.kind === 'route')) {
      const key = `e:route:${w.id}:${e.label}`;
      eNodes.push({ key, label: e.label, sub: e.via, y: nextY(), width: textWidth(e.label, monoFont) + PAD_X * 2 });
      const net = e.network && w.networks.includes(e.network) ? e.network : traefik ? w.networks.find((n) => traefik.networks.includes(n)) : undefined;
      if (net) {
        edges.push({ from: key, to: `n:${net}`, kind: 'route', title: `${e.label} → ${e.via ?? 'proxy'} on ${net}` });
      } else if (traefik && traefik.id !== w.id) {
        edges.push({ from: key, to: `w:${w.id}`, kind: 'broken', title: `${w.name} shares no network with ${traefik.name}, so this route may not reach it` });
      } else {
        edges.push({ from: key, to: `w:${w.id}`, kind: 'route', title: `${e.label} → ${w.name}` });
      }
    }
    const ports = w.entrypoints.filter((x) => x.kind === 'port');
    if (ports.length) {
      const key = `e:ports:${w.id}`;
      const label = `host ${ports.map((p) => p.label.split(' ')[0]).join(' ')}`;
      const local = ports.every((p) => p.localOnly);
      eNodes.push({ key, label, sub: local ? 'localhost only' : undefined, y: nextY(), width: textWidth(label, monoFont) + PAD_X * 2 });
      edges.push({ from: key, to: `w:${w.id}`, kind: 'port', title: `${w.name}: ${ports.map((p) => p.label + (p.localOnly ? ' (localhost only)' : '')).join(', ')}` });
    }
  }
  spread(eNodes, ENTRY_ROW, TOP);
  for (const w of containers) for (const n of w.networks) if (shownNetworks.has(n)) edges.push({ from: `n:${n}`, to: `w:${w.id}`, kind: 'member' });

  // Columns sized to their widest label.
  const colW = (nodes: Node[], min: number) => Math.max(min, ...nodes.map((n) => n.width));
  const eW = colW(eNodes, 120);
  const nW = colW(nNodes, 110);
  const cW = colW(cNodes, 130);
  const x = { e: 0, n: eW + GAP, c: eW + GAP + nW + GAP };
  const width = x.c + cW + 2;
  const height = Math.max(...[...eNodes, ...nNodes, ...cNodes].map((n) => n.y), TOP) + NODE_H + 8;

  const pos = new Map<string, { x: number; y: number; w: number }>();
  for (const n of eNodes) pos.set(n.key, { x: x.e + eW - n.width, y: n.y, w: n.width }); // right-aligned towards the networks
  for (const n of nNodes) pos.set(n.key, { x: x.n + (nW - n.width) / 2, y: n.y, w: n.width });
  for (const n of cNodes) pos.set(n.key, { x: x.c, y: n.y, w: n.width });

  const path = (e: Edge): string => {
    const a = pos.get(e.from)!;
    const b = pos.get(e.to)!;
    const x1 = a.x + a.w;
    const y1 = a.y + NODE_H / 2;
    const x2 = b.x;
    const y2 = b.y + NODE_H / 2;
    const dx = Math.max(30, (x2 - x1) / 2);
    return `M${x1.toFixed(1)},${y1.toFixed(1)} C${(x1 + dx).toFixed(1)},${y1.toFixed(1)} ${(x2 - dx).toFixed(1)},${y2.toFixed(1)} ${x2.toFixed(1)},${y2.toFixed(1)}`;
  };

  const edgeSvg = edges.map(
    (e) => html`<path class="net-edge net-edge-${e.kind}" d="${path(e)}" data-a="${e.from}" data-b="${e.to}">${e.title ? html`<title>${e.title}</title>` : ''}</path>`
  );

  const box = (n: Node, cls: string, extra: SafeHtml | string = '') => {
    const p = pos.get(n.key)!;
    return html`<rect class="net-box ${cls}" x="${p.x}" y="${p.y}" width="${p.w}" height="${NODE_H}" rx="7" />${extra}`;
  };

  const entrySvg = eNodes.map((n) => {
    const p = pos.get(n.key)!;
    const isPort = n.key.startsWith('e:ports:');
    return html`<g class="net-node net-entry" data-key="${n.key}">
      <title>${n.label}${n.sub ? ` (${n.sub})` : ''}</title>
      ${box(n, isPort ? 'net-box-port' : 'net-box-route')}
      <text class="net-text-mono" x="${p.x + PAD_X}" y="${p.y + 16}">${n.label}</text>
    </g>`;
  });

  const netSvg = nNodes.map((n) => {
    const p = pos.get(n.key)!;
    return html`<g class="net-node net-hub" data-key="${n.key}">
      <title>Docker network ${n.label}: ${n.sub} container(s) shown</title>
      ${box(n, 'net-box-hub')}
      <text class="net-text-mono" x="${p.x + PAD_X}" y="${p.y + 16}">${n.label}</text>
      <text class="net-text-count" x="${p.x + p.w - PAD_X}" y="${p.y + 16}" text-anchor="end">${n.sub}</text>
    </g>`;
  });

  const containerSvg = cNodes.map((n) => {
    const p = pos.get(n.key)!;
    const w = n.workload!;
    const tone = containerTone(w);
    const stopped = w.state === 'exited' || w.state === 'dead';
    const priv = w.privileges.map((x) => PRIVILEGE_LABEL[x.kind]).join(', ');
    const label = `${w.name}: ${w.state}${w.health ? `, ${w.health}` : ''}${w.watched ? '' : ', not watched'}${priv ? `, ${priv}` : ''}`;
    return html`<g class="net-node net-container tone-${tone}${w.watched ? '' : ' is-peer'}${stopped ? ' is-stopped' : ''}${priv ? ' is-privileged' : ''}"
        data-key="${n.key}" data-details="${w.id}" tabindex="0" role="button" aria-label="${label}">
      <title>${label}</title>
      ${box(n, 'net-box-container')}
      <circle class="net-dot" cx="${p.x + PAD_X + 3}" cy="${p.y + NODE_H / 2}" r="4" />
      <text class="net-text" x="${p.x + PAD_X + 14}" y="${p.y + 16}">${w.name}</text>
      ${priv ? html`<text class="net-text-priv" x="${p.x + p.w - PAD_X}" y="${p.y + 16}" text-anchor="end">⚠</text>` : ''}
    </g>`;
  });

  setHtml(
    target,
    html`
      <div class="net-legend muted meta">
        <span><i class="legend-line legend-route"></i>Traefik route</span>
        <span><i class="legend-line legend-port"></i>Published host port</span>
        <span><i class="legend-line legend-broken"></i>Route with no shared network</span>
        <span>⚠ Host-level privilege</span>
        ${peers.length ? html`<span class="net-peer-key">Dimmed: not watched, shares a network</span>` : ''}
      </div>
      <div class="net-scroll">
        <svg class="net-map" viewBox="0 0 ${width} ${height}" width="${width}" height="${height}" role="group" aria-label="Network map: entrypoints, Docker networks and containers">
          <text class="net-heading" x="${x.e + eW}" y="14" text-anchor="end">ENTRYPOINTS</text>
          <text class="net-heading" x="${x.n + nW / 2}" y="14" text-anchor="middle">NETWORKS</text>
          <text class="net-heading" x="${x.c}" y="14">CONTAINERS</text>
          <g class="net-edges">${edgeSvg}</g>
          ${entrySvg}${netSvg}${containerSvg}
        </svg>
      </div>
    `
  );
  bindHighlight(target);
}

/** Hover or focus a node: light up its edges and neighbours, dim the rest. */
function bindHighlight(target: HTMLElement): void {
  const svg = target.querySelector('svg');
  if (!svg) return;
  const clear = () => {
    svg.classList.remove('has-focus');
    svg.querySelectorAll('.is-lit').forEach((el) => el.classList.remove('is-lit'));
  };
  const light = (key: string) => {
    clear();
    svg.classList.add('has-focus');
    const keys = new Set([key]);
    svg.querySelectorAll<SVGPathElement>('.net-edge').forEach((p) => {
      if (p.dataset.a === key || p.dataset.b === key) {
        p.classList.add('is-lit');
        keys.add(p.dataset.a!);
        keys.add(p.dataset.b!);
      }
    });
    svg.querySelectorAll<SVGGElement>('.net-node').forEach((g) => keys.has(g.dataset.key!) && g.classList.add('is-lit'));
  };
  const onEnter = (e: Event) => {
    const g = (e.target as Element).closest<SVGGElement>('.net-node');
    if (g?.dataset.key) light(g.dataset.key);
  };
  svg.addEventListener('mouseover', onEnter);
  svg.addEventListener('focusin', onEnter);
  svg.addEventListener('mouseleave', clear);
  svg.addEventListener('focusout', clear);
}
