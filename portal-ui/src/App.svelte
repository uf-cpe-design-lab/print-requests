<!--
  The portal: one page that reads the address. / is the request form, /my the
  requester's own requests, /r/<secret> and /my/<id> one request.
-->
<script lang="ts">
  import { Alert, AlertDescription, AlertTitle, Skeleton, Toaster } from '@prusa/connect-ui/primitives';

  import Shell from './components/Shell.svelte';
  import { get } from './lib/api';
  import type { Config } from './lib/types';
  import FormPage from './pages/FormPage.svelte';
  import MyPage from './pages/MyPage.svelte';
  import TrackPage from './pages/TrackPage.svelte';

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

  const page = $derived(path === '/' ? 'form' : path === '/my' ? 'my' : track || owned ? 'track' : 'missing');
</script>

<Toaster position="top-center" />

<Shell serviceName={config?.service_name ?? ''} contact={config?.contact ?? ''} current={page}>
  {#if failed}
    <Alert variant="destructive">
      <AlertTitle>The portal could not load</AlertTitle>
      <AlertDescription>{failed}</AlertDescription>
    </Alert>
  {:else if !config}
    <div class="flex flex-col gap-4" aria-busy="true">
      <Skeleton class="h-8 w-2/3" />
      <Skeleton class="h-4 w-full" />
      <Skeleton class="h-48 w-full" />
    </div>
  {:else if page === 'form'}
    <FormPage {config} />
  {:else if page === 'my'}
    <MyPage {config} />
  {:else if page === 'track'}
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
