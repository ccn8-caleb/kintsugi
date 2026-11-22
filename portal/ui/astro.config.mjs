import { defineConfig } from 'astro/config';

export default defineConfig({
  output: 'static',
  build: {
    format: 'file',
  },
  server: {
    port: 4321,
  },
  vite: {
    server: {
      proxy: {
        '/api': 'http://localhost:8080',
        '/healthz': 'http://localhost:8080',
      },
    },
  },
});