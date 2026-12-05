<!--
  A requester's own requests, after signing in with a link sent by e-mail.
-->
<script lang="ts">
  import InboxIcon from '@lucide/svelte/icons/inbox';
  import MailIcon from '@lucide/svelte/icons/mail';
  import LinkButton from '../components/LinkButton.svelte';
  import {
    Alert,
    AlertDescription,
    AlertTitle,
    Badge,
    Button,
    Card,
    CardContent,
    CardDescription,
    CardHeader,
    CardTitle,
    EmptyState,
    Field,
    Input,
    PageHeader,
    Progress,
    Skeleton,
    toast,
  } from '@prusa/connect-ui/primitives';

  import { get, send } from '../lib/api';
  import { dateTime, statusVariant } from '../lib/format';
  import type { Config, PublicView } from '../lib/types';

  let { config }: { config: Config } = $props();

  let loading = $state(true);
  let signedIn = $state('');
  let rows = $state<PublicView[]>([]);
  let failed = $state('');

  // svelte-ignore state_referenced_locally
  let email = $state(config.email);
  let asking = $state(false);
  let sent = $state<{ mailed: boolean; link?: string } | undefined>();
  let askError = $state('');

  const expired = new URLSearchParams(window.location.search).get('signin') === 'expired';

  async function load() {
    loading = true;
    try {
      const answer = await get<{ email: string; requests: PublicView[] }>('/api/my');
      signedIn = answer.email;
      rows = answer.requests ?? [];
    } catch (err) {
      failed = (err as Error).message;
    } finally {
      loading = false;
    }
  }

  async function ask(event: SubmitEvent) {
    event.preventDefault();
    askError = '';
    if (!email.trim()) {
      askError = 'Your e-mail address is missing.';
      return;
    }
    asking = true;
    try {
      sent = await send<{ mailed: boolean; link?: string }>('POST', '/api/signin', { email: email.trim() });
    } catch (err) {
      askError = (err as Error).message;
    } finally {
      asking = false;
    }
  }

  async function signOut() {
    await send('POST', '/api/signout').catch(() => {});
    toast.success('Signed out');
    signedIn = '';
    rows = [];
    sent = undefined;
  }

  void load();
</script>

<div class="flex flex-col gap-6">
  <PageHeader title="My requests">
    {#snippet actions()}
      {#if signedIn}
        <Button variant="secondary" onclick={signOut}>Sign out</Button>
      {/if}
    {/snippet}
  </PageHeader>

  {#if failed}
    <Alert variant="destructive"><AlertDescription>{failed}</AlertDescription></Alert>
  {:else if loading}
    <div class="flex flex-col gap-3"><Skeleton class="h-20 w-full" /><Skeleton class="h-20 w-full" /></div>
  {:else if !signedIn}
    <Card class="max-w-lg">
      <CardHeader>
        <CardTitle>Sign in by e-mail</CardTitle>
        <CardDescription>We send you a link that signs you in on this device. It works once, for 20 minutes.</CardDescription>
      </CardHeader>
      <CardContent class="flex flex-col gap-4">
        {#if expired}
          <Alert variant="warning"><AlertDescription>That sign-in link no longer works. Ask for a new one.</AlertDescription></Alert>
        {/if}
        {#if sent}
          {#if sent.link}
            <Alert variant="info">
              <AlertTitle>No mail server is set up</AlertTitle>
              <AlertDescription>No e-mail is sent yet, so here is your link.</AlertDescription>
            </Alert>
            <LinkButton href={sent.link}>Sign in</LinkButton>
          {:else}
            <Alert variant="success">
              <MailIcon />
              <AlertTitle>Check your e-mail</AlertTitle>
              <AlertDescription>If {email} may use the portal, a sign-in link is on its way.</AlertDescription>
            </Alert>
          {/if}
        {:else}
          <form class="flex flex-col gap-3" novalidate onsubmit={ask}>
            <Field
              label="E-mail"
              description={(config.allowed_domains ?? []).length ? `Your ${(config.allowed_domains ?? []).map((d) => '@' + d).join(' or ')} address.` : undefined}
              error={askError}
              control={Input}
              controlProps={{ type: 'email', value: email, autocomplete: 'email', oninput: (e: Event) => (email = (e.currentTarget as HTMLInputElement).value) }}
            />
            <div><Button type="submit" pending={asking}>Send me a link</Button></div>
          </form>
        {/if}
      </CardContent>
    </Card>
  {:else if rows.length === 0}
    <Card>
      <CardContent>
        <EmptyState icon={InboxIcon} heading="No requests yet" headingLevel="h2" description="Requests sent from {signedIn} show up here.">
          {#snippet action()}<LinkButton href="/">Send a request</LinkButton>{/snippet}
        </EmptyState>
      </CardContent>
    </Card>
  {:else}
    <p class="text-sm text-muted-foreground">Signed in as {signedIn}.</p>
    <div class="flex flex-col gap-2">
      {#each rows as row (row.id)}
        <a href="/my/{row.id}" class="block rounded-card outline-none focus-visible:ring-2 focus-visible:ring-ring">
          <Card density="compact" class="transition-colors hover:bg-accent/50">
            <CardContent class="flex flex-col gap-2">
              <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
                <span class="font-mono text-xs text-muted-foreground">{row.label}</span>
                <span class="min-w-0 flex-1 truncate font-medium">{row.title}</span>
                <Badge variant={statusVariant(row.status)}>{row.status_label}</Badge>
              </div>
              <div class="flex items-center gap-3 text-xs text-muted-foreground">
                <span>{dateTime(row.created_at)}</span>
                <span>{row.files.length} file(s)</span>
                {#if row.total > 0}
                  <Progress class="max-w-32 flex-1" size="sm" value={row.printed} max={row.total} aria-label="Printed parts" />
                  <span class="tabular-nums">{row.printed}/{row.total} printed</span>
                {/if}
              </div>
            </CardContent>
          </Card>
        </a>
      {/each}
    </div>
  {/if}
</div>
