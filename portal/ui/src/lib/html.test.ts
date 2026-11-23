import { describe, expect, it } from 'vitest';
import { escapeHtml, html, joinHtml, SafeHtml } from './html';

const evil = `<img src=x onerror="alert(1)">`;

describe('html template', () => {
  it('escapes interpolated text', () => {
    expect(html`<td>${evil}</td>`.value).toBe('<td>&lt;img src=x onerror=&quot;alert(1)&quot;&gt;</td>');
  });

  it('escapes quotes so values cannot break out of attributes', () => {
    expect(html`<b data-x="${`" onclick="x`}">`.value).toBe('<b data-x="&quot; onclick=&quot;x">');
    expect(html`<b data-x='${`' onclick='x`}'>`.value).toBe(`<b data-x='&#39; onclick=&#39;x'>`);
  });

  it('keeps nested html results unescaped and renders arrays in order', () => {
    const rows = ['<a>', 1].map((v) => html`<td>${v}</td>`);
    expect(html`<tr>${rows}</tr>`.value).toBe('<tr><td>&lt;a&gt;</td><td>1</td></tr>');
  });

  it('renders null, undefined and false as nothing, but keeps 0', () => {
    expect(html`${null}${undefined}${false}${0}`.value).toBe('0');
  });

  it('does not trust strings that merely look like markup', () => {
    const notSafe = { value: '<script>' } as unknown as string;
    expect(html`${notSafe}`.value).toBe('[object Object]');
    expect(html`${new SafeHtml('<br>')}`.value).toBe('<br>');
  });
});

describe('joinHtml', () => {
  it('joins rendered items with an escaped separator', () => {
    expect(joinHtml([html`<code>${'a&b'}</code>`, html`<code>c</code>`], ' & ').value).toBe(
      '<code>a&amp;b</code> &amp; <code>c</code>'
    );
  });
});

describe('escapeHtml', () => {
  it('escapes all five special characters', () => {
    expect(escapeHtml(`&<>"'`)).toBe('&amp;&lt;&gt;&quot;&#39;');
  });
});
