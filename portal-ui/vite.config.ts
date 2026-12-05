import { fileURLToPath } from 'node:url';

import { svelte } from '@sveltejs/vite-plugin-svelte';
import tailwindcss from '@tailwindcss/vite';
import { defineConfig } from 'vite';

// The library ships the texts of the whole Connect app, in every language,
// in one module. The portal draws only the library's own components, so it
// keeps the keys they read and drops the rest, more than half the bundle.
const KEPT_TEXTS = /^\s+'(primitives|passwordInput|table)\./;
const slimCatalogues = () => ({
  name: 'print-requests:slim-catalogues',
  enforce: 'pre' as const,
  transform(code: string, id: string) {
    if (!/[\\/]i18n[\\/]catalogues\.(js|ts)$/.test(id)) return undefined;
    const lines = code.split('\n').filter((line) => !/^\s+'[^']+':/.test(line) || KEPT_TEXTS.test(line));
    return { code: lines.join('\n'), map: null };
  },
});

// The portal is a page of its own, served by the module on its own port, so
// it is a plain Vite build and not a module bundle: Svelte and the library are
// bundled in. The Go server embeds the output and serves index.html for every
// page and /assets/<file> for the rest, so every asset lands flat in assets/.
export default defineConfig({
  plugins: [slimCatalogues(), tailwindcss(), svelte()],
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
