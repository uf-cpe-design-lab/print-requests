<!--
  The portal: one page that reads the address. / is the request form, /my the
  requester's own requests, /r/<secret> and /my/<id> one request. Each page
  loads on its own, beside the config, so a tracking link does not download
  the form.
-->
<script lang="ts">
  import { Alert, AlertDescription, AlertTitle, Skeleton, Toaster } from '@prusa/connect-ui/primitives';

  import Shell from './components/Shell.svelte';
  import { get } from './lib/api';
  import type { Config } from './lib/types';
  import type FormPageType from './pages/FormPage.svelte';
  import type MyPageType from './pages/MyPage.svelte';
  import type TrackPageType from './pages/TrackPage.svelte';

  const path = window.location.pathname.replace(/\/+$/, '') || '/';
  const track = path.match(/^\/r\/([^/]+)$/);
  const owned = path.match(/^\/my\/([^/]+)$/);

  let config = $state<Config | undefined>();
  let failed = $state('');

  get<Config>('/api/config')
    .then((answer) => {
      config = answer;
      document.title = answer.form?.title || `${answer.service_name} print requests`;
    })
    .catch((err: Error) => (failed = err.message));

  const page = path === '/' ? 'form' : path === '/my' ? 'my' : track || owned ? 'track' : 'missing';

  let FormPage = $state<typeof FormPageType | undefined>();
  let MyPage = $state<typeof MyPageType | undefined>();
  let TrackPage = $state<typeof TrackPageType | undefined>();
  const pageFailed = (err: Error) => (failed = `This page did not load: ${err.message}`);
  if (page === 'form') import('./pages/FormPage.svelte').then((m) => (FormPage = m.default), pageFailed);
  if (page === 'my') import('./pages/MyPage.svelte').then((m) => (MyPage = m.default), pageFailed);
  if (page === 'track') import('./pages/TrackPage.svelte').then((m) => (TrackPage = m.default), pageFailed);
  const loaded = $derived(page === 'missing' || !!(FormPage ?? MyPage ?? TrackPage));
</script>

<Toaster position="top-center" />

<Shell serviceName={config?.service_name ?? ''} contact={config?.contact ?? ''} current={page}>
  {#if failed}
    <Alert variant="destructive">
      <AlertTitle>The portal could not load</AlertTitle>
      <AlertDescription>{failed}</AlertDescription>
    </Alert>
  {:else if !config || !loaded}
    <div class="flex flex-col gap-4" aria-busy="true">
      <Skeleton class="h-8 w-2/3" />
      <Skeleton class="h-4 w-full" />
      <Skeleton class="h-48 w-full" />
    </div>
  {:else if page === 'form' && FormPage}
    <FormPage {config} />
  {:else if page === 'my' && MyPage}
    <MyPage {config} />
  {:else if page === 'track' && TrackPage}
    <TrackPage
      api={track ? `/api/track/${track[1]}` : `/api/my/${owned?.[1] ?? ''}`}
      signedIn={!!owned}
    />
  {:else}
    <Alert>
      <AlertTitle>No page here</AlertTitle>
      <AlertDescription><a class="underline" href="/">Go to the request form</a>.</AlertDescription>
    </Alert>
  {/if}
</Shell>
