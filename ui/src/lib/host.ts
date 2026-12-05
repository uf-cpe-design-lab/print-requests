// The host this module was handed, held for its pages. The setup runs before
// any component mounts, so a module-level holder rather than Svelte context.
import type { ModuleHost } from '@prusa/connect-ui/slots';

import { Api } from './api';

let held: { host: ModuleHost; api: Api } | undefined;

export const holdHost = (host: ModuleHost): void => {
  if (host.signal.aborted) return;
  held = { host, api: new Api(host) };
  host.signal.addEventListener('abort', () => {
    if (held?.host === host) held = undefined;
  }, { once: true });
};

export const heldHost = (): ModuleHost => {
  if (!held) throw new Error('print-requests drew a page before its setup ran');
  return held.host;
};

export const heldApi = (): Api => {
  if (!held) throw new Error('print-requests drew a page before its setup ran');
  return held.api;
};
