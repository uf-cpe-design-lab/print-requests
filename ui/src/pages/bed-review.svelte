<!--
  The review of a bed that ended: staff mark the parts that did not come out
  right, which go back for a reprint. Shown on the Beds tab. With the bed's
  plate, a part and its object light up together, and clicking an object
  ticks its part, so a broken part is found by where it sat on the bed.
-->
<script lang="ts">
  import { Alert, AlertDescription, Badge, Button, Checkbox, Input } from '@prusa/connect-ui/primitives';
  import { untrack } from 'svelte';

  import BedMap, { type MapObject } from '../components/bed-map.svelte';
  import PartName from '../components/part-name.svelte';
  import TextInput from '../components/text-input.svelte';
  import { problemOf } from '../lib/api';
  import { heldApi } from '../lib/host';
  import { partLabel, type Bed } from '../lib/types';

  let {
    bed,
    ondone,
    large = false,
    objects = [],
    showPlate = false,
    highlight = undefined,
    onhighlight = undefined,
  }: {
    bed: Bed;
    ondone: () => void;
    large?: boolean;
    /** The objects of the bed's G-code as its plate draws them. */
    objects?: MapObject[];
    showPlate?: boolean;
    /** The object lit on the bed's card, so its chip, its object and its
     * row light up together. Without onhighlight the review lights its own. */
    highlight?: number | undefined;
    onhighlight?: ((id: number | undefined) => void) | undefined;
  } = $props();

  const api = heldApi();

  // The printer's own verdict comes ticked: a cancelled object, or every part
  // of a print that did not finish. Read once: a refresh of the bed must not
  // undo what staff already ticked.
  let reprint = $state<Record<string, boolean>>(
    untrack(() => Object.fromEntries(bed.parts.map((p) => [`${p.request_id}/${p.part_id}`, p.result === 'reprint']))),
  );
  let note = $state('');
  let busy = $state(false);
  let problem = $state('');

  const count = $derived(Object.values(reprint).filter(Boolean).length);
  // A part staff took off the print is not reviewed.
  const reviewed = $derived(bed.parts.filter((p) => p.result !== 'dropped' && p.result !== 'again'));

  const keyOf = (p: Bed['parts'][number]) => `${p.request_id}/${p.part_id}`;

  // The object under the pointer, on the plate or through its part's row.
  let own = $state<number | undefined>(undefined);
  const lit = $derived(onhighlight ? highlight : own);
  const light = (id: number | undefined) => (onhighlight ? onhighlight(id) : (own = id));
  const plate = $derived(
    objects.map((o) => {
      const part = reviewed.find((p) => p.object_id === o.id);
      return { ...o, marked: part ? !!reprint[keyOf(part)] : false };
    }),
  );
  const toggle = (id: number) => {
    const part = reviewed.find((p) => p.object_id === id);
    if (part) reprint[keyOf(part)] = !reprint[keyOf(part)];
  };

  const save = async () => {
    busy = true;
    problem = '';
    try {
      await api.reviewBed(bed.id, Object.entries(reprint).filter(([, on]) => on).map(([k]) => k), note);
      ondone();
    } catch (error) {
      problem = problemOf(error);
    } finally {
      busy = false;
    }
  };
</script>

<div class="flex flex-col gap-3">
  <p class="text-sm">
    {#if bed.outcome && bed.outcome !== 'finished'}
      <strong class="text-destructive-text">The print {bed.outcome}.</strong> Every part is ticked for a reprint; untick the good ones.
    {:else}
      Tick the parts that did not come out right. The rest are marked printed.
    {/if}
  </p>
  {#if showPlate}
    <BedMap objects={plate} bed={bed.gcode?.bed} highlight={lit} onhover={light} onpick={toggle} />
    <p class="-mt-1 text-xs text-muted-foreground">Click a part on the plate to tick it for a reprint.</p>
  {/if}
  <ul class="flex flex-col gap-1.5">
    {#each reviewed as p (p.part_id)}
      {@const k = `${p.request_id}/${p.part_id}`}
      <li>
        <label
          class={[
            'flex min-w-0 cursor-pointer items-center gap-2 rounded-input border px-2 transition-colors',
            large ? 'py-3 text-base' : 'py-1.5 text-sm',
            reprint[k] ? 'border-destructive bg-destructive/10' : 'border-border hover:bg-muted',
            p.object_id !== undefined && lit === p.object_id && 'ring-2 ring-primary',
          ]}
          onpointerenter={() => light(p.object_id)}
          onpointerleave={() => light(undefined)}
        >
          <Checkbox checked={!!reprint[k]} onCheckedChange={(on: boolean) => (reprint[k] = on)} class={large ? 'size-5' : ''} />
          <span class="flex min-w-0 flex-1 flex-col">
            <PartName name={partLabel(p)} requestId={p.request_id} fileId={p.file_id} class="font-medium" />
            <span class="truncate text-xs text-muted-foreground">
              {p.label} {p.requester}{p.object_id !== undefined ? ` · object ${p.object_id}` : ''}
            </span>
          </span>
          {#if bed.objects?.some((o) => o.cancelled && o.name === p.object)}
            <Badge variant="destructive" size="sm" title="Cancelled on the printer">skipped</Badge>
          {/if}
          <Badge variant={reprint[k] ? 'destructive' : 'success'} size="sm">{reprint[k] ? 'reprint' : 'good'}</Badge>
        </label>
      </li>
    {/each}
  </ul>
  <TextInput placeholder="Note (optional)" bind:value={note} aria-label="Note" />
  {#if problem}<Alert variant="destructive"><AlertDescription>{problem}</AlertDescription></Alert>{/if}
  <Button size={large ? 'lg' : 'md'} disabled={busy} pending={busy} onclick={save}>
    {count === 0 ? 'All good, save' : `Save · ${count} to reprint`}
  </Button>
</div>
