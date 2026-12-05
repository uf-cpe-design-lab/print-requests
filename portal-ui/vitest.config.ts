import { svelte } from '@sveltejs/vite-plugin-svelte';
import { svelteTesting } from '@testing-library/svelte/vite';
import { defineConfig } from 'vitest/config';

// The portal's tests run in Node with jsdom, not in a browser: Testing
// Library renders the components and user-event drives them. svelteTesting()
// adds the `browser` resolve condition, so Svelte's client runtime is used and
// not its server one, and unmounts every component after its test.
export default defineConfig({
  plugins: [svelte(), svelteTesting()],
  resolve: {
    // The library is linked from ../.core, which has its own copy of Svelte.
    dedupe: ['svelte'],
  },
  test: {
    environment: 'jsdom',
    include: ['src/**/*.test.ts'],
    exclude: ['src/vendor/**', 'node_modules/**'],
    setupFiles: ['./src/test/setup.ts'],
    // The library and its Svelte dependencies ship .svelte files, which have
    // to go through the Svelte plugin rather than straight to Node.
    server: { deps: { inline: [/@prusa\/connect-ui/, /bits-ui/, /svelte-sonner/, /runed/, /svelte-toolbelt/, /@lucide\/svelte/] } },
    restoreMocks: true,
    unstubGlobals: true,
  },
});
