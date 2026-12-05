import { createRawSnippet } from 'svelte';

/** A snippet of fixed HTML, for a component's children. */
export const html = (markup: string) => createRawSnippet(() => ({ render: () => markup }));
