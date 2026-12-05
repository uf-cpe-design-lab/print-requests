// The unit and component tests: vitest in jsdom with Testing Library. Kept
// apart from vite.config.ts, whose function the module build calls.
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { svelteTesting } from '@testing-library/svelte/vite';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  plugins: [svelte(), svelteTesting()],
  resolve: {
    // Svelte's browser build, not its server one.
    conditions: ['browser'],
    // The library is linked from ../.core with a Svelte of its own; one
    // runtime must serve both, as the app's import map does in a page.
    dedupe: ['svelte'],
  },
  test: {
    environment: 'jsdom',
    include: ['src/**/*.test.ts'],
    setupFiles: ['./src/test/setup.ts'],
    restoreMocks: true,
  },
});
