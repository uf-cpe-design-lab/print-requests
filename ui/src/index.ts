// The bundle's entry: the app calls what this default-exports with the host.
import { defineModule } from '@prusa/connect-ui/slots';

import { holdHost } from './lib/host';
import RequestsPage from './pages/requests-page.svelte';
import './styles.css';

export default defineModule((host) => {
  holdHost(host);
  host.register.page('requests', RequestsPage);
});
