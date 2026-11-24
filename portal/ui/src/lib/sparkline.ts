// Tiny inline SVG sparklines (no dependencies). Colour comes from CSS (currentColor).
import { html, type SafeHtml } from './html';

const W = 100;
const H = 24;

/**
 * How to scale the line:
 * - { minTop }: from zero up to the series maximum or minTop, whichever is
 *   larger (CPU: 1% vs 2% should look small, not fill the box).
 * - { minSpan }: from the series minimum up to at least minimum + minSpan
 *   (memory: the change matters, not the distance from zero).
 */
export type SparkScale = { minTop: number } | { minSpan: number };

export function sparklinePoints(values: number[], scale: SparkScale): string {
  if (values.length < 2) return '';
  const max = Math.max(...values);
  const bottom = 'minSpan' in scale ? Math.min(...values) : 0;
  const top = 'minSpan' in scale ? Math.max(max, bottom + scale.minSpan) : Math.max(scale.minTop, max);
  const range = top - bottom || 1;
  const step = W / (values.length - 1);
  return values
    .map((v, i) => `${(i * step).toFixed(1)},${(H - 1 - (Math.max(0, v - bottom) / range) * (H - 2)).toFixed(1)}`)
    .join(' ');
}

/** An SVG sparkline, or an empty placeholder until there are two samples. */
export function sparkline(values: number[], scale: SparkScale, label: string): SafeHtml {
  const points = sparklinePoints(values, scale);
  if (!points) return html`<span class="sparkline sparkline-empty" aria-hidden="true"></span>`;
  return html`<svg class="sparkline" viewBox="0 0 ${W} ${H}" preserveAspectRatio="none" role="img" aria-label="${label}">
    <polyline points="${points}" fill="none" stroke="currentColor" stroke-width="1.5" vector-effect="non-scaling-stroke" stroke-linejoin="round" />
  </svg>`;
}
