<!--
  One request as staff work on it: the decision, what the requester answered,
  each file with how it is to be printed, the parts, the estimate and the
  conversation.
-->
<script lang="ts">
  import {
    Alert,
    AlertDescription,
    Badge,
    Button,
    Card,
    CardContent,
    CardHeader,
    CardTitle,
    Checkbox,
    Input,
    KeyValueList,
    Progress,
    Label,
    Skeleton,
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
    Textarea,
  } from '@prusa/connect-ui/primitives';
  import DownloadIcon from '@lucide/svelte/icons/download';
  import UploadIcon from '@lucide/svelte/icons/upload';
  import RefreshIcon from '@lucide/svelte/icons/refresh-cw';
  import { onDestroy, onMount } from 'svelte';

  import MaterialPicker from '../components/material-picker.svelte';
  import ModelPreview from '../components/model-preview.svelte';
  import MaterialPill from '../components/material-pill.svelte';
  import TextInput from '../components/text-input.svelte';
  import { problemOf } from '../lib/api';
  import { heldApi } from '../lib/host';
  import {
    ANY_MATERIAL,
    decisionLabel,
    STATUS_LABEL,
    formatDuration,
    formatSize,
    formatWhen,
    partLabel,
    settingsLine,
    statusTone,
    type Choice,
    type Estimate,
    type Part,
    type RequestView,
  } from '../lib/types';

  let { id, onchange }: { id: string; onchange: () => void } = $props();

  const api = heldApi();

  let request = $state<RequestView | undefined>(undefined);
  let materials = $state<Choice[]>([]);
  let problem = $state('');
  let busy = $state(false);

  let decision = $state('');
  let message = $state('');
  let comment = $state('');
  let commentPublic = $state(true);
  let editing = $state<string | undefined>(undefined); // part id, or 'request'
  let editChoices = $state<string[]>([]);
  let attachFile = $state<File | undefined>(undefined);
  let attachCopies = $state<number | undefined>(1);
  let attachProgress = $state<number | undefined>(undefined);

  const uploadAttached = async () => {
    const file = attachFile;
    if (!file) return;
    attachProgress = 0;
    const done = await act(() =>
      api.uploadRequestFile(id, file, Math.min(Math.max(attachCopies ?? 1, 1), 50), (sent, total) => (attachProgress = total ? sent / total : 0)),
    );
    attachProgress = undefined;
    if (done) attachFile = undefined;
  };
  let timer: ReturnType<typeof setInterval> | undefined;

  const byName = $derived(new Map(materials.map((c) => [c.name, c])));
  const pending = $derived(
    request?.estimate?.state === 'pending' || !!request?.files.some((f) => f.estimate?.state === 'pending'),
  );

  const load = async () => {
    try {
      request = await api.request(id);
      problem = '';
    } catch (error) {
      problem = problemOf(error);
    }
  };

  const act = async (work: () => Promise<RequestView>) => {
    busy = true;
    problem = '';
    try {
      request = await work();
      onchange();
      return true;
    } catch (error) {
      problem = problemOf(error);
      return false;
    } finally {
      busy = false;
    }
  };

  onMount(async () => {
    void load();
    // A slicer estimate lands a while after the request opens.
    timer = setInterval(() => {
      if (pending && !document.hidden) void load();
    }, 4000);
    try {
      materials = (await api.materials()).catalog.choices;
    } catch {
      materials = [];
    }
  });
  onDestroy(() => clearInterval(timer));

  const decide = async () => {
    if (await act(() => api.decide(id, decision, message))) {
      decision = '';
      message = '';
    }
  };

  const sendComment = async () => {
    if (!comment.trim()) return;
    if (await act(() => api.comment(id, comment, commentPublic))) comment = '';
  };

  const openFile = async (fileId = '') => {
    try {
      const { url } = await api.download(id, fileId);
      // Review note: url is a one-time download link the module's server made on
      // the operator's portal_url, declared under egress in module.yaml
      // (from: ui). Staff open it in a new tab to download the request's files.
      window.open(url, '_blank', 'noopener');
    } catch (error) {
      problem = problemOf(error);
    }
  };

  const startEdit = (target: string, current: string[]) => {
    editing = target;
    // No preference is what an empty choice means, so it is not pre-chosen:
    // the first pill pressed becomes the first choice.
    editChoices = current.filter((name) => name !== ANY_MATERIAL);
  };

  const saveChoices = async () => {
    const target = editing;
    const ok = target === 'request'
      ? await act(() => api.editParts(id, editChoices, []))
      : await act(() => api.editParts(id, undefined, [{ id: target, materials: editChoices }]));
    if (ok) editing = undefined;
  };

  const clearOwn = (part: Part) => act(() => api.editParts(id, undefined, [{ id: part.id, materials: [] }]));
  const setDropped = (part: Part, dropped: boolean) => act(() => api.editParts(id, undefined, [{ id: part.id, dropped }]));

  const needsMessage = $derived(decision === 'changes' || decision === 'rejected' || decision === 'canceled');
  const partTone = (status: string) =>
    status === 'printed' ? 'success' : status === 'dropped' ? 'secondary' : status === 'review' ? 'warning' : 'info';

  const estimateText = (estimate?: Estimate): string => {
    if (!estimate) return '';
    switch (estimate.state) {
      case 'pending':
        return 'Slicing…';
      case 'unsupported':
        return 'No automatic estimate for this kind of file';
      case 'failed':
        return estimate.detail ? `Slicing failed: ${estimate.detail}` : 'Slicing failed';
      default:
        return `${formatDuration(estimate.seconds)} · ${Math.round(estimate.grams ?? 0)} g`;
    }
  };

  // The server builds 3D previews of the meshes it reads.
  const previewable = (name: string) => /\.(stl|obj|3mf)$/i.test(name);
  const colourOf = (name?: string) => (name ? byName.get(name)?.color : undefined);

  const who = (entry: { who: string }) =>
    entry.who === 'requester' ? request!.name : entry.who === 'system' ? 'System' : entry.who.replace(/^user:/, '');
</script>

{#snippet materialEditor(title: string)}
  <div class="flex flex-col gap-3 rounded-card border border-border p-3">
    <h4 class="text-sm font-medium">{title}</h4>
    <MaterialPicker value={editChoices} choices={materials} onchange={(next) => (editChoices = next)} />
    <div class="flex gap-2">
      <Button size="sm" disabled={busy} pending={busy} onclick={saveChoices}>Save</Button>
      <Button size="sm" variant="ghost" onclick={() => (editing = undefined)}>Cancel</Button>
    </div>
  </div>
{/snippet}

<Card>
  {#if !request}
    <CardContent class="flex flex-col gap-3">
      {#if problem}
        <Alert variant="destructive"><AlertDescription>{problem}</AlertDescription></Alert>
      {:else}
        <Skeleton class="h-5 w-24" />
        <Skeleton class="h-7 w-2/3" />
        <Skeleton class="h-24 w-full" />
      {/if}
    </CardContent>
  {:else}
    <CardHeader>
      <span class="text-xs text-muted-foreground"><span class="font-mono">{request.label}</span> · sent {formatWhen(request.created_at)}</span>
      <CardTitle class="text-lg">{request.title}</CardTitle>
      <span class="flex flex-wrap items-center gap-2 text-sm">
        <Badge variant={statusTone(request.status)}>{STATUS_LABEL[request.status] ?? request.status}</Badge>
        <span>{request.name}</span>
        <a class="text-link hover:underline" href="mailto:{request.email}">{request.email}</a>
        {#if request.group}<span class="text-muted-foreground">{request.group}</span>{/if}
      </span>
    </CardHeader>

    <CardContent class="flex flex-col gap-6">
      {#if problem}
        <Alert variant="destructive"><AlertDescription>{problem}</AlertDescription></Alert>
      {/if}

      {#if request.status === 'unconfirmed'}
        <Alert>
          <AlertDescription>
            {request.name.split(' ')[0] || 'The requester'} has not confirmed their e-mail address yet, so this request waits off the
            board. If you know who sent it, confirm it for them.
          </AlertDescription>
        </Alert>
      {/if}

      {#if request.next.length}
        <section class="flex flex-col gap-3 rounded-card bg-muted p-3" aria-label="Decision">
          <div class="flex flex-wrap gap-2">
            {#each request.next as next (next)}
              <Button
                size="sm"
                variant={decision === next || (!decision && ((next === 'approved' && !['ready', 'picked_up', 'completed'].includes(request.status)) || next === 'picked_up' || (next === 'submitted' && request.status === 'unconfirmed')))
                  ? 'default'
                  : next === 'rejected' || next === 'canceled'
                    ? 'destructive'
                    : 'secondary'}
                onclick={() => (decision = decision === next ? '' : next)}
              >
                {decisionLabel(next, request.status)}
              </Button>
            {/each}
          </div>
          {#if decision}
            <Textarea
              bind:value={message}
              aria-label="Message to the requester"
              placeholder={needsMessage ? 'Tell the requester why (they get this by e-mail)' : 'Optional message to the requester'}
            />
            <div>
              <Button size="sm" disabled={busy || (needsMessage && !message.trim())} pending={busy} onclick={decide}>
                {decisionLabel(decision, request.status)} and e-mail {request.name.split(' ')[0]}
              </Button>
            </div>
          {/if}
        </section>
      {/if}

      {#if request.answers.length}
        <section class="flex flex-col gap-2">
          <h3 class="text-sm font-semibold">Answers</h3>
          <KeyValueList
            rows={request.answers.map((a) => ({ id: a.id, label: a.label, value: a.text, wrap: a.type === 'textarea' }))}
          />
        </section>
      {/if}

      <section class="flex flex-col gap-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h3 class="text-sm font-semibold">Files</h3>
          <div class="flex flex-wrap items-center gap-1">
            <Button variant="ghost" size="sm" class="shrink-0 whitespace-nowrap" disabled={busy} onclick={() => document.getElementById(`attach-${id}`)?.click()}>
              <UploadIcon aria-hidden="true" /> Upload a file
            </Button>
            <input
              id="attach-{id}"
              class="hidden"
              type="file"
              accept=".stl,.3mf,.obj,.step,.stp,.amf"
              onchange={(e) => {
                attachFile = e.currentTarget.files?.[0];
                attachCopies = 1;
                e.currentTarget.value = '';
              }}
            />
            {#if request.files.length > 1}
              <Button variant="ghost" size="sm" class="shrink-0 whitespace-nowrap" onclick={() => openFile('')}>
                <DownloadIcon aria-hidden="true" /> All as zip
              </Button>
            {/if}
          </div>
        </div>
        {#if attachFile}
          <div class="flex flex-col gap-2 rounded-card border border-border p-3">
            <p class="text-xs text-muted-foreground">
              The file takes this request's materials and print settings, and its parts wait for a bed like the others.
            </p>
            <div class="flex flex-wrap items-end gap-2">
              <div class="flex min-w-48 flex-1 flex-col gap-1.5">
                <span class="text-sm">File</span>
                <span class="truncate text-sm font-medium">{attachFile.name} <span class="text-xs font-normal text-muted-foreground">{formatSize(attachFile.size)}</span></span>
              </div>
              <div class="flex flex-col gap-1.5">
                <Label for="attach-copies">Copies</Label>
                <TextInput id="attach-copies" asNumber class="w-20" type="number" min="1" max="50" bind:value={attachCopies} />
              </div>
              <Button size="md" disabled={busy} pending={attachProgress !== undefined} onclick={uploadAttached}>Upload</Button>
              <Button variant="ghost" size="md" disabled={attachProgress !== undefined} onclick={() => (attachFile = undefined)}>Cancel</Button>
            </div>
            {#if attachProgress !== undefined}
              <Progress value={attachProgress * 100} aria-label="Upload of {attachFile.name}" />
            {/if}
          </div>
        {/if}
        <div class="flex flex-col gap-2">
          {#each request.files as file (file.id)}
            <div class="flex flex-col gap-3 rounded-card border border-border p-3 @md:flex-row">
              {#if previewable(file.name)}
                <ModelPreview
                  load={() => api.fileMesh(id, file.id)}
                  label={file.name}
                  colour={colourOf(file.settings?.materials?.[0] ?? request!.options.materials[0])}
                />
              {/if}
              <div class="flex min-w-0 flex-1 flex-col gap-2">
              <div class="flex flex-wrap items-center gap-2">
                <span class="min-w-0 truncate text-sm font-medium">{file.name}</span>
                <span class="text-xs text-muted-foreground">{formatSize(file.size)}</span>
                <Button variant="ghost" size="icon-sm" label="Download {file.name}" onclick={() => openFile(file.id)}>
                  <DownloadIcon aria-hidden="true" />
                </Button>
                {#if file.settings?.own}<Badge variant="outline" size="sm">own settings</Badge>{/if}
                {#if file.added_by && file.added_by !== 'requester'}<Badge variant="secondary" size="sm">added by staff</Badge>{/if}
                {#if file.estimate}
                  <span class="ms-auto text-xs {file.estimate.state === 'failed' ? 'text-destructive-text' : 'text-muted-foreground'}">
                    {estimateText(file.estimate)}
                  </span>
                {/if}
              </div>
              {#if file.settings}
                <p class="text-sm">{settingsLine(file.settings)}</p>
                {#if file.settings.materials?.length}
                  <div class="flex flex-wrap gap-1.5">
                    {#each file.settings.materials as name, i (name)}
                      <MaterialPill {name} choice={byName.get(name)} order={file.settings.materials.length > 1 ? i + 1 : undefined} />
                    {/each}
                  </div>
                {/if}
                {#if file.settings.description}
                  <p class="text-sm whitespace-pre-wrap text-muted-foreground">{file.settings.description}</p>
                {/if}
                {@const custom = (file.settings.answers ?? []).filter((a) => !['material', 'layer_height', 'infill', 'supports', 'copies', 'description'].includes(a.id))}
                {#if custom.length}
                  <KeyValueList rows={custom.map((a) => ({ id: a.id, label: a.label, value: a.text }))} />
                {/if}
              {/if}
              </div>
            </div>
          {/each}
        </div>
      </section>

      <section class="flex flex-col gap-2">
        <div class="flex flex-wrap items-center gap-2 text-sm">
          <h3 class="font-semibold">Material for parts without their own</h3>
          <div class="flex flex-wrap gap-1.5">
            {#each request.options.materials as name, i (name)}
              <MaterialPill {name} choice={byName.get(name)} order={request.options.materials.length > 1 ? i + 1 : undefined} />
            {/each}
          </div>
          <Button variant="link" size="sm" onclick={() => startEdit('request', request!.options.materials)}>Change</Button>
        </div>
        {#if editing === 'request'}
          {@render materialEditor('Material for every part without its own')}
        {/if}
      </section>

      <section class="flex flex-col gap-2">
        <h3 class="text-sm font-semibold">Parts · {request.printed} of {request.total} printed</h3>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Part</TableHead>
              <TableHead>Material</TableHead>
              <TableHead>State</TableHead>
              <TableHead><span class="sr-only">Actions</span></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {#each request.parts as part (part.id)}
              <TableRow class={part.status === 'dropped' ? 'opacity-50' : ''}>
                <TableCell>
                  {partLabel(part)}
                  {#if part.prints > 1}<span class="text-xs text-muted-foreground"> · printed {part.prints}×</span>{/if}
                </TableCell>
                <TableCell class="text-xs">
                  {#if part.materials?.length}
                    <span class="flex flex-wrap items-center gap-1">
                      {#each part.materials as name (name)}<MaterialPill {name} choice={byName.get(name)} />{/each}
                      <Button variant="link" size="sm" onclick={() => clearOwn(part)}>Use the file's</Button>
                    </span>
                  {:else}
                    <Button variant="link" size="sm" class="px-0" onclick={() => startEdit(part.id, [])}>Own material</Button>
                  {/if}
                </TableCell>
                <TableCell><Badge variant={partTone(part.status)}>{part.status}</Badge></TableCell>
                <TableCell class="text-end">
                  {#if part.status === 'waiting'}
                    <Button variant="ghost" size="sm" onclick={() => setDropped(part, true)}>Drop</Button>
                  {:else if part.status === 'dropped'}
                    <Button variant="ghost" size="sm" onclick={() => setDropped(part, false)}>Restore</Button>
                  {/if}
                </TableCell>
              </TableRow>
              {#if editing === part.id}
                <TableRow>
                  <TableCell colspan={4}>{@render materialEditor(`Material for ${partLabel(part)}`)}</TableCell>
                </TableRow>
              {/if}
            {/each}
          </TableBody>
        </Table>
      </section>

      <section class="flex flex-col gap-2">
        <div class="flex flex-wrap items-center gap-2">
          <h3 class="text-sm font-semibold">Estimate</h3>
          {#if request.estimate}
            <span class="text-sm {request.estimate.state === 'failed' ? 'text-destructive-text' : ''}">{estimateText(request.estimate)}</span>
            <Badge variant="outline" size="sm">slicer</Badge>
          {/if}
          <Button class="ms-auto" variant="secondary" size="sm" disabled={busy || pending} onclick={() => act(() => api.autoEstimate(id))}>
            <RefreshIcon aria-hidden="true" /> Estimate by slicing
          </Button>
        </div>
        {#if request.estimate?.detail && request.estimate.state !== 'failed'}
          <p class="text-xs text-muted-foreground">{request.estimate.detail}</p>
        {/if}
        <p class="text-xs text-muted-foreground">
          Once its parts are on a sliced bed, the requester also sees that bed's print time and how many beds wait before it.
        </p>
      </section>

      <section class="flex flex-col gap-2">
        <h3 class="text-sm font-semibold">Conversation</h3>
        <Textarea bind:value={comment} placeholder="Write a comment" aria-label="Comment" />
        <div class="flex flex-wrap items-center gap-3 text-sm">
          <Label class="flex items-center gap-2">
            <Checkbox bind:checked={commentPublic} /> E-mail it to the requester
          </Label>
          <Button size="sm" disabled={busy || !comment.trim()} onclick={sendComment}>{commentPublic ? 'Send' : 'Save note'}</Button>
        </div>
        <ol class="flex flex-col gap-2">
          {#each [...request.timeline].reverse() as entry, i (i)}
            <li
              class={[
                'rounded-card p-2 text-sm',
                entry.kind === 'note' && 'border border-dashed border-border',
                entry.who === 'requester' && 'bg-muted',
              ]}
            >
              <span class="flex flex-wrap items-center gap-1 text-xs text-muted-foreground">
                {who(entry)} · {formatWhen(entry.at)}
                {#if entry.kind === 'note'} · note for staff{/if}
                {#if entry.status}<Badge variant={statusTone(entry.status)} size="sm">{STATUS_LABEL[entry.status] ?? entry.status}</Badge>{/if}
              </span>
              {#if entry.text}<p class="whitespace-pre-wrap">{entry.text}</p>{/if}
            </li>
          {/each}
        </ol>
      </section>
    </CardContent>
  {/if}
</Card>
