import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';

export default defineConfig({
  plugins: [svelte()],
  // Con VITE_API_MODE=real, `npm run dev` usa los servicios que levanta `make up`.
  server: { proxy: { '/api': 'http://localhost:8080', '/mcp': 'http://localhost:8080' } },
  test: { include: ['src/**/*.test.ts'] },
} as never);
