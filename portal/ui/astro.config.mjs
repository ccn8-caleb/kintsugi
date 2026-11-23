import { defineConfig } from 'astro/config';

// Monaco's editor.main also bundles the CSS/HTML/JSON/TypeScript language
// services and an LSP client, with ~9.5 MB of web workers the template builder
// never uses (it only highlights YAML and HCL). Replace those modules with
// empty ones at build time.
const monacoUnusedServices =
  /monaco-editor\/esm\/vs\/(languages\/features\/(css|html|json|typescript)\/register|external\/monaco-lsp-client\/out\/index)\.js$/;

const monacoSlim = {
  name: 'kintsugi-monaco-slim',
  enforce: 'pre',
  load(id) {
    if (monacoUnusedServices.test(id.split('?')[0])) return 'export {};';
  },
};

export default defineConfig({
  output: 'static',
  build: {
    format: 'file',
  },
  server: {
    port: 4321,
  },
  vite: {
    plugins: [monacoSlim],
    server: {
      proxy: {
        '/api': 'http://localhost:9500',
        '/healthz': 'http://localhost:9500',
      },
    },
  },
});
