import { fileURLToPath } from 'node:url';

import { svelte } from '@sveltejs/vite-plugin-svelte';
import tailwindcss from '@tailwindcss/vite';
import { defineConfig } from 'vite';

// The portal is a page of its own, served by the module on its own port, so
// it is a plain Vite build and not a module bundle: Svelte and the library are
// bundled in. The Go server embeds the output and serves index.html for every
// page and /assets/<file> for the rest, so every asset lands flat in assets/.
export default defineConfig({
  plugins: [tailwindcss(), svelte()],
  resolve: {
    // The library is linked from ../.core, which has its own copy of Svelte.
    // One runtime only, or its components and ours do not share state.
    dedupe: ['svelte'],
  },
  build: {
    outDir: fileURLToPath(new URL('../internal/portal/static/', import.meta.url)),
    emptyOutDir: true,
    assetsDir: 'assets',
    assetsInlineLimit: 0,
    chunkSizeWarningLimit: 1500,
  },
  server: {
    proxy: { '/api': 'http://localhost:8091', '/signin': 'http://localhost:8091', '/dl': 'http://localhost:8091' },
  },
});
