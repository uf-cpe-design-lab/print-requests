import { Toaster } from '@prusa/connect-ui/primitives';
import { render } from '@testing-library/svelte';

/** Mounts the library's toaster, as App does, so toasts can be read. */
export const withToaster = () => render(Toaster, { position: 'top-center' });
