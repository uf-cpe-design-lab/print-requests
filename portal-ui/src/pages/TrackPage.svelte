<!--
  One request as its requester reads it: status, answers, files with their
  settings and estimates, the parts, the conversation and, while one of its
  parts prints, the printer's camera.
-->
<script lang="ts">
  import CameraIcon from '@lucide/svelte/icons/camera';
  import RefreshIcon from '@lucide/svelte/icons/refresh-cw';
  import ModelPreview from '../components/ModelPreview.svelte';
  import {
    Alert,
    AlertDescription,
    AlertTitle,
    Badge,
    Button,
    Card,
    CardAction,
    CardContent,
    CardDescription,
    CardHeader,
    CardTitle,
    ConfirmDialog,
    KeyValueList,
    PageHeader,
    Progress,
    Skeleton,
    Textarea,
    toast,
  } from '@prusa/connect-ui/primitives';
  import { onDestroy } from 'svelte';

  import { get, send } from '../lib/api';
  import { bytes, dateTime, duration, grams, partVariant, statusVariant } from '../lib/format';
  import type { Estimate, PublicBed, PublicView } from '../lib/types';

  let { api, signedIn }: { api: string; signedIn: boolean } = $props();

  let view = $state<PublicView | undefined>();
  let failed = $state('');
  let comment = $state('');
  let posting = $state(false);
  let cancelOpen = $state(false);
  let tick = $state(Date.now()); // when the snapshot was asked for
  let now = $state(Date.now());

  const SNAPSHOT_EVERY = 20000;
  const age = $derived(Math.max(0, Math.round((now - tick) / 1000)));

  async function load() {
    try {
      view = await get<PublicView>(api);
      document.title = `${view.label} ${view.title}`;
    } catch (err) {
      failed = (err as Error).message;
    }
  }

  async function post(event: SubmitEvent) {
    event.preventDefault();
    if (!comment.trim()) return;
    posting = true;
    try {
      view = await send<PublicView>('POST', `${api}/comments`, { text: comment.trim() });
      comment = '';
      toast.success('Sent');
    } catch (err) {
      toast.error((err as Error).message);
    } finally {
      posting = false;
    }
  }

  async function cancel() {
    try {
      view = await send<PublicView>('POST', `${api}/cancel`);
      toast.success('The request is canceled');
    } catch (err) {
      toast.error((err as Error).message);
    }
  }

  // Refresh the page's data every 30 s and the snapshot every 20 s, and
  // neither while the tab is hidden.
  const data = setInterval(() => {
    if (!document.hidden) void load();
  }, 30000);
  const camera = setInterval(() => {
    now = Date.now();
    if (!document.hidden && now - tick >= SNAPSHOT_EVERY) tick = now;
  }, 1000);
  onDestroy(() => {
    clearInterval(data);
    clearInterval(camera);
  });

  void load();

  const estimateText = (e: Estimate | undefined): string => {
    if (!e) return '';
    if (e.state === 'pending') return 'Estimating…';
    if (e.state === 'done' || e.state === 'manual') return `${duration(e.seconds)} · ${grams(e.grams)}`;
    return e.detail ?? '';
  };

  const answerRows = $derived(
    (view?.answers ?? []).map((a) => ({ id: a.id, label: a.label, value: a.text })),
  );

  /** What a requester reads of the bed a part is on. */
  function bedText(bed: PublicBed): string {
    const sliced = bed.seconds
      ? `the plate prints in ${duration(bed.seconds)}${bed.grams ? `, ${grams(bed.grams)}` : ''}${bed.parts > 1 ? ` with ${bed.parts} parts` : ''}`
      : 'the plate is sliced';
    if (bed.status === 'printing' || bed.status === 'sending') return `Printing now: ${sliced}.`;
    if (bed.status === 'finished') return 'The plate finished; staff are checking it.';
    const queue = bed.ahead === 0 ? 'It is next for a free printer' : `${bed.ahead} plate${bed.ahead === 1 ? '' : 's'} wait before it`;
    return `Sliced: ${sliced}. ${queue}.`;
  }
</script>

{#if failed}
  <Alert variant="destructive">
    <AlertTitle>{signedIn ? 'This request is not here' : 'This tracking link does not work'}</AlertTitle>
    <AlertDescription>
      {failed}
      {#if signedIn}<a class="underline" href="/my">See your requests</a>.{/if}
    </AlertDescription>
  </Alert>
{:else if !view}
  <div class="flex flex-col gap-4"><Skeleton class="h-8 w-1/2" /><Skeleton class="h-32 w-full" /><Skeleton class="h-48 w-full" /></div>
{:else}
  <div class="flex flex-col gap-6">
    <div class="flex flex-col gap-2">
      <span class="font-mono text-xs text-muted-foreground">{view.label} · sent {dateTime(view.created_at)}</span>
      <PageHeader title={view.title}>
        {#snippet actions()}
          {#if view?.can_cancel}
            <ConfirmDialog
              bind:open={cancelOpen}
              title="Cancel this request?"
              description="Staff stop working on it. You can send a new request any time."
              confirmLabel="Cancel the request"
              variant="destructive"
              onConfirm={cancel}
            >
              {#snippet trigger({ props })}
                <Button variant="secondary" {...props}>Cancel request</Button>
              {/snippet}
            </ConfirmDialog>
          {/if}
        {/snippet}
      </PageHeader>
      <div class="flex flex-wrap items-center gap-3">
        <Badge variant={statusVariant(view.status)} size="md">{view.status_label}</Badge>
        {#if view.total > 0}
          <div class="flex min-w-48 flex-1 items-center gap-2">
            <Progress class="max-w-60 flex-1" value={view.printed} max={view.total} aria-label="Printed parts" />
            <span class="text-sm tabular-nums text-muted-foreground">{view.printed} of {view.total} printed</span>
          </div>
        {/if}
      </div>
    </div>

    {#if view.status === 'unconfirmed'}
      <Alert variant="warning"><AlertDescription>Open the link we e-mailed you to send this request.</AlertDescription></Alert>
    {/if}

    {#if view.camera}
      <Card>
        <CardHeader>
          <CardTitle class="flex items-center gap-2"><CameraIcon class="size-4" /> Printing now</CardTitle>
          <CardDescription>
            Snapshot from {view.printer || 'the printer'}, {age < 3 ? 'taken just now' : `taken ${age} s ago`}. It refreshes every 20 s.
          </CardDescription>
          <CardAction>
            <Button size="icon-sm" variant="ghost" label="Take a new snapshot" onclick={() => (tick = now = Date.now())}>
              <RefreshIcon />
            </Button>
          </CardAction>
        </CardHeader>
        <CardContent>
          <img class="aspect-video w-full rounded-md bg-muted object-contain" src="{api}/camera?t={tick}" alt="The printer printing your part" />
        </CardContent>
      </Card>
    {/if}

    <div class="grid gap-6 @3xl:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
      <Card>
        <CardHeader><CardTitle>Request</CardTitle></CardHeader>
        <CardContent class="flex flex-col gap-4">
          <KeyValueList
            rows={[{ id: 'name', label: 'Name', value: view.name }, { id: 'email', label: 'E-mail', value: view.email }, ...answerRows]}
          />
          {#if view.estimate}
            <div class="flex items-baseline justify-between gap-3 rounded-md border border-border p-3">
              <span class="text-sm text-muted-foreground">Estimate</span>
              <span class="text-right font-medium tabular-nums">{estimateText(view.estimate)}</span>
            </div>
          {/if}
        </CardContent>
      </Card>

      <Card>
        <CardHeader><CardTitle>Parts</CardTitle></CardHeader>
        <CardContent>
          {#if view.parts.length === 0}
            <p class="text-sm text-muted-foreground">No parts yet.</p>
          {:else}
            <ul class="flex flex-col divide-y divide-border">
              {#each view.parts as part, i (i)}
                <li class="flex flex-col gap-0.5 py-2 first:pt-0 last:pb-0">
                  <span class="flex items-center gap-2">
                    <span class="min-w-0 flex-1 truncate text-sm">{part.name}{part.copy > 1 ? ` · copy ${part.copy}` : ''}</span>
                    <span class="hidden max-w-40 truncate text-xs text-muted-foreground sm:inline">{part.materials?.[0] ?? ''}</span>
                    <Badge size="sm" variant={partVariant(part.status)}>{part.status}</Badge>
                  </span>
                  {#if part.bed}
                    <span class="text-xs text-muted-foreground">{bedText(part.bed)}</span>
                  {/if}
                </li>
              {/each}
            </ul>
          {/if}
        </CardContent>
      </Card>
    </div>

    <Card>
      <CardHeader><CardTitle>Files</CardTitle></CardHeader>
      <CardContent class="flex flex-col gap-4">
        {#each view.files as file (file.id)}
          <div class="flex flex-col gap-3 rounded-md border border-border p-3 sm:flex-row">
            {#if /\.(stl|obj|3mf)$/i.test(file.name)}
              <ModelPreview url="{api}/files/{encodeURIComponent(file.id)}/mesh" label={file.name} colour={file.color} />
            {/if}
            <div class="flex min-w-0 flex-1 flex-col gap-2">
              <div class="flex flex-wrap items-baseline justify-between gap-x-3">
                <span class="min-w-0 truncate font-medium">{file.name}</span>
                <span class="text-xs text-muted-foreground">{bytes(file.size)}</span>
              </div>
              {#if file.settings?.answers?.length}
                <KeyValueList rows={file.settings.answers.map((a) => ({ id: a.id, label: a.label, value: a.text }))} />
              {/if}
              {#if file.estimate}
                <p class="text-xs text-muted-foreground">Estimate: {estimateText(file.estimate)}</p>
              {/if}
            </div>
          </div>
        {/each}
      </CardContent>
    </Card>

    <Card>
      <CardHeader>
        <CardTitle>Conversation</CardTitle>
        <CardDescription>Messages between you and staff. They also arrive by e-mail.</CardDescription>
      </CardHeader>
      <CardContent class="flex flex-col gap-4">
        <ol class="flex flex-col gap-3">
          {#each view.timeline as entry, i (i)}
            <li class={['flex flex-col gap-0.5', entry.from === 'you' && 'items-end']}>
              <div
                class={[
                  'max-w-[85%] rounded-lg px-3 py-2 text-sm whitespace-pre-line',
                  entry.kind === 'comment' && entry.from === 'you' && 'bg-primary text-primary-foreground',
                  entry.kind === 'comment' && entry.from === 'staff' && 'bg-accent',
                  entry.kind !== 'comment' && 'border border-dashed border-border text-muted-foreground',
                ]}
              >
                {entry.text}
              </div>
              <span class="text-xs text-muted-foreground">{entry.from === 'you' ? 'You' : entry.from === 'staff' ? 'Staff' : 'Update'} · {dateTime(entry.at)}</span>
            </li>
          {/each}
        </ol>
        {#if !['canceled', 'picked_up', 'completed', 'rejected'].includes(view.status)}
          <form class="flex flex-col gap-2" onsubmit={post}>
            <Textarea aria-label="Write to staff" placeholder="Write to staff" rows={3} bind:value={comment} />
            <div><Button type="submit" pending={posting} disabled={!comment.trim()}>Send</Button></div>
          </form>
        {/if}
      </CardContent>
    </Card>
  </div>
{/if}
