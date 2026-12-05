<!--
  Print requests: the board of requests, the beds, the form requesters fill in
  and the setup, one tab each. The section is the container the children read
  their width from, so the board's list and detail stack on a narrow page.
-->
<script lang="ts">
  import {
    Alert,
    AlertDescription,
    Badge,
    Button,
    Card,
    CardContent,
    Chip,
    Tabs,
    TabsContent,
    TabsList,
    TabsTrigger,
    EmptyState,
    ListingNoMatch,
    ListingSearch,
    ListingSort,

    ListingSkeleton,
    PageHeader,
  } from '@prusa/connect-ui/primitives';
  import ClipboardListIcon from '@lucide/svelte/icons/clipboard-list';
  import FormIcon from '@lucide/svelte/icons/file-pen-line';
  import InboxIcon from '@lucide/svelte/icons/inbox';
  import LayersIcon from '@lucide/svelte/icons/layers';
  import MessageIcon from '@lucide/svelte/icons/message-square';
  import PlusIcon from '@lucide/svelte/icons/plus';
  import SettingsIcon from '@lucide/svelte/icons/settings';
  import { onDestroy, onMount } from 'svelte';

  import { problemOf } from '../lib/api';
  import { heldApi } from '../lib/host';
  import { STATUS_LABEL, formatDuration, statusTone, type Summary } from '../lib/types';
  import BedsTab from './beds-tab.svelte';
  import FormTab from './form-tab.svelte';
  import RequestDetail from './request-detail.svelte';
  import SetupTab from './setup-tab.svelte';

  const api = heldApi();

  type Filter = 'all' | 'open' | 'review' | 'printing' | 'ready' | 'closed';

  const FILTERS: { id: Filter; label: string; statuses: string[] }[] = [
    { id: 'all', label: 'All', statuses: [] },
    // Everything not finished: sent, being worked on or waiting for pickup,
    // and, greyed at the end, requests whose requester has not confirmed
    // their e-mail address yet.
    { id: 'open', label: 'Active', statuses: ['submitted', 'changes', 'approved', 'printing', 'ready', 'unconfirmed'] },
    { id: 'review', label: 'To review', statuses: ['submitted', 'changes'] },
    { id: 'printing', label: 'Approved & printing', statuses: ['approved', 'printing'] },
    { id: 'ready', label: 'Ready for pickup', statuses: ['ready'] },
    { id: 'closed', label: 'Closed', statuses: ['picked_up', 'completed', 'rejected', 'canceled'] },
  ];

  let tab = $state('board');
  // The Beds tab's own controls sit on the tab line.
  let bedsTab = $state<ReturnType<typeof BedsTab> | undefined>();
  let bedsBuilding = $state(false);

  let filter = $state<Filter>('open');
  let search = $state('');
  let rows = $state<Summary[]>([]);
  let loaded = $state(false);
  let problem = $state('');
  let open = $state<string | undefined>(undefined);
  let timer: ReturnType<typeof setInterval> | undefined;

  const count = (f: (typeof FILTERS)[number]) =>
    rows.filter((r) => !f.statuses.length || f.statuses.includes(r.status)).length;

  // How the list is ordered: by where a request is in its life, by when it
  // was sent, or by when it is needed.
  const SORTS = [
    { field: 'stage', label: 'Stage', order: 'asc' },
    { field: 'submitted', label: 'Submitted', order: 'desc' },
    { field: 'needed', label: 'Needed by', order: 'asc' },
  ] as const;
  // An unconfirmed request waits on its requester, not on staff: after the
  // requests staff can act on.
  const STAGE = ['submitted', 'changes', 'approved', 'printing', 'ready', 'unconfirmed', 'picked_up', 'completed', 'rejected', 'canceled'];
  let sortField = $state<string>('stage');
  let sortOrder = $state<'asc' | 'desc'>('asc');

  const stageOf = (status: string) => {
    const at = STAGE.indexOf(status);
    return at === -1 ? STAGE.length : at;
  };
  const byField = (a: Summary, b: Summary): number => {
    if (sortField === 'stage') return stageOf(a.status) - stageOf(b.status);
    if (sortField === 'needed') {
      // A request with no deadline goes last either way.
      if (!a.needed_by || !b.needed_by) return 0;
      return a.needed_by.localeCompare(b.needed_by);
    }
    return a.created_at.localeCompare(b.created_at);
  };

  const shown = $derived.by(() => {
    const chosen = FILTERS.find((f) => f.id === filter)!;
    const needle = search.trim().toLowerCase();
    const flip = sortOrder === 'desc' ? -1 : 1;
    return rows
      .filter((r) => (chosen.statuses.length ? chosen.statuses.includes(r.status) : true))
      .filter((r) => !needle || `${r.label} ${r.title} ${r.name} ${r.email} ${r.group}`.toLowerCase().includes(needle))
      .sort((a, b) => {
        if (sortField === 'needed' && !a.needed_by !== !b.needed_by) return a.needed_by ? -1 : 1;
        // Within a stage or a day, the oldest request first.
        return flip * byField(a, b) || a.created_at.localeCompare(b.created_at);
      });
  });

  const toReview = $derived(count(FILTERS.find((f) => f.id === 'review')!));

  // What waits on the Beds tab: beds sliced and ready to send, and approved
  // parts on no bed yet.
  let bedsReady = $state(0);
  let partsWaiting = $state(0);

  const refreshBeds = async () => {
    try {
      const [{ beds }, { candidates }] = await Promise.all([api.beds(), api.candidates('')]);
      bedsReady = beds.filter((b) => b.status === 'prepared' && b.gcode).length;
      partsWaiting = candidates.length;
    } catch {
      // The Beds tab shows its own problem.
    }
  };

  const refresh = async () => {
    void refreshBeds();
    try {
      rows = (await api.requests()).requests ?? [];
      problem = '';
    } catch (error) {
      problem = problemOf(error);
    } finally {
      loaded = true;
    }
  };

  const TABS = [
    { id: 'board', label: 'Requests', icon: InboxIcon },
    { id: 'beds', label: 'Beds', icon: LayersIcon },
    { id: 'form', label: 'Form', icon: FormIcon },
    { id: 'setup', label: 'Materials & setup', icon: SettingsIcon },
  ] as const;

  const overdue = (day?: string) => !!day && day < new Date().toISOString().slice(0, 10);

  onMount(() => {
    void refresh();
    timer = setInterval(() => {
      if (!document.hidden) void refresh();
    }, 20000);
  });
  onDestroy(() => clearInterval(timer));
</script>

{#snippet board()}
  <div class="flex flex-col gap-4">
    <div class="flex flex-wrap items-center gap-2">
      {#each FILTERS as f (f.id)}
        <Chip selected={filter === f.id} count={count(f)} onclick={() => (filter = f.id)}>{f.label}</Chip>
      {/each}
      <div class="ms-auto">
        <ListingSort
          choices={SORTS}
          field={sortField}
          order={sortOrder}
          onSort={(field: string, order: 'asc' | 'desc') => {
            sortField = field;
            sortOrder = order;
          }}
        />
      </div>
      <ListingSearch
        class="w-full @md:w-64"
        value={search}
        onValue={(next) => (search = next)}
        label="Search the requests"
        placeholder="Name, title, e-mail…"
      />
    </div>

    <div class="grid items-start gap-4 @4xl:grid-cols-[minmax(0,1fr)_minmax(0,1.35fr)]">
      <Card density="flush">
        <CardContent>
          {#if !loaded}
            <div class="p-4"><ListingSkeleton label="Reading the requests" rows={5} /></div>
          {:else if rows.length === 0}
            <EmptyState
              headingLevel="h2"
              icon={InboxIcon}
              heading="No requests yet"
              description="Requests people send from the portal land here."
            />
          {:else if shown.length === 0}
            <ListingNoMatch
              headingLevel="h2"
              heading="Nothing here"
              description={search ? 'No request matches the search.' : 'No request is in this state.'}
              onClear={() => {
                search = '';
                filter = 'all';
              }}
            />
          {:else}
            <ul class="flex flex-col divide-y divide-border">
              {#each shown as row (row.id)}
                <li>
                  <button
                    type="button"
                    class={[
                      'flex w-full flex-col gap-1 px-4 py-3 text-start transition-colors hover:bg-muted focus-visible:bg-muted focus-visible:outline-none',
                      open === row.id && 'bg-muted',
                      row.status === 'unconfirmed' && 'opacity-60',
                    ]}
                    title={row.status === 'unconfirmed' ? 'The requester has not confirmed their e-mail address yet.' : undefined}
                    aria-current={open === row.id ? 'true' : undefined}
                    onclick={() => (open = row.id)}
                  >
                    <span class="flex min-w-0 items-center gap-2">
                      <span class="font-mono text-xs text-muted-foreground">{row.label}</span>
                      <span class="truncate font-medium">{row.title}</span>
                      <Badge variant={statusTone(row.status)} class="ms-auto shrink-0">{STATUS_LABEL[row.status] ?? row.status}</Badge>
                    </span>
                    <span class="flex flex-wrap gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
                      <span>{row.name}{row.group ? ` · ${row.group}` : ''}</span>
                      <span>{row.total} part{row.total === 1 ? '' : 's'}{row.printed ? `, ${row.printed} printed` : ''}</span>
                      {#if row.needed_by}
                        <span class={overdue(row.needed_by) ? 'font-medium text-destructive-text' : ''}>by {row.needed_by}</span>
                      {/if}
                      {#if row.estimate?.seconds}
                        <span>{formatDuration(row.estimate.seconds)} · {Math.round(row.estimate.grams ?? 0)} g</span>
                      {:else if row.estimate?.state === 'pending'}
                        <span>estimating…</span>
                      {/if}
                    </span>
                    {#if row.last_comment}
                      <span class="flex min-w-0 items-center gap-1 text-xs">
                        <MessageIcon class="size-3 shrink-0 text-muted-foreground" aria-hidden="true" />
                        <span class="truncate">{row.last_comment}</span>
                      </span>
                    {/if}
                  </button>
                </li>
              {/each}
            </ul>
          {/if}
        </CardContent>
      </Card>

      {#if open}
        {#key open}
          <RequestDetail id={open} onchange={refresh} />
        {/key}
      {:else}
        <Card class="@max-4xl:hidden">
          <CardContent>
            <EmptyState
              headingLevel="h2"
              icon={ClipboardListIcon}
              heading="Choose a request"
              description="Review it, write to its requester or change its parts."
            />
          </CardContent>
        </Card>
      {/if}
    </div>
  </div>
{/snippet}

{#snippet beds()}<BedsTab bind:this={bedsTab} bind:building={bedsBuilding} />{/snippet}
{#snippet formTab()}<FormTab />{/snippet}
{#snippet setup()}<SetupTab />{/snippet}

<section class="@container flex flex-col gap-4">
  <PageHeader title="Print requests" />

  {#if problem}
    <Alert variant="destructive"><AlertDescription>{problem}</AlertDescription></Alert>
  {/if}

  <svelte:boundary onerror={(error) => console.error('[print-requests]', error)}>
  <Tabs value={tab} onValueChange={(next: string) => { tab = next; void refresh(); }} class="w-full gap-6">
    <div class="flex flex-wrap items-center gap-x-6 gap-y-3">
    <TabsList class="h-auto gap-6">
      {#each TABS as t (t.id)}
        <TabsTrigger value={t.id} class="min-h-11">
          <span>{t.label}</span>
          {#if t.id === 'board' && toReview > 0}
            <Badge variant={statusTone('submitted')} class="ms-1 tabular-nums" title="New requests to review">{toReview} new</Badge>
          {/if}
          {#if t.id === 'beds' && bedsReady > 0}
            <Badge variant="success" class="ms-1 tabular-nums" title="Beds sliced and ready to send to a printer">{bedsReady} ready</Badge>
          {/if}
          {#if t.id === 'beds' && partsWaiting > 0}
            <Badge variant="warning" class="ms-1 tabular-nums" title="Approved parts on no bed yet">{partsWaiting} waiting</Badge>
          {/if}
        </TabsTrigger>
      {/each}
    </TabsList>
    {#if tab === 'beds' && !bedsBuilding}
      <Button class="ms-auto" onclick={() => bedsTab?.newBed()}><PlusIcon aria-hidden="true" /> New bed</Button>
    {/if}
    </div>
    {#each TABS as t (t.id)}
      <TabsContent value={t.id}>
        {#if t.id === tab}
          {#if t.id === 'board'}{@render board()}
          {:else if t.id === 'beds'}{@render beds()}
          {:else if t.id === 'form'}{@render formTab()}
          {:else}{@render setup()}{/if}
        {/if}
      </TabsContent>
    {/each}
  </Tabs>
    {#snippet failed(error, reset)}
      <Alert variant="destructive">
        <AlertDescription class="flex flex-wrap items-center gap-3">
          <span>This tab stopped working: {error instanceof Error ? error.message : String(error)}</span>
          <Button size="sm" variant="secondary" onclick={reset}>Try again</Button>
        </AlertDescription>
      </Alert>
    {/snippet}
  </svelte:boundary>
</section>
