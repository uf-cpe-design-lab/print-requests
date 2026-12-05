<!--
  The review of a bed that ended: staff mark the parts that did not come out
  right, which go back for a reprint. Shown on the Beds tab.
-->
<script lang="ts">
  import { Alert, AlertDescription, Badge, Button, Checkbox, Input } from '@prusa/connect-ui/primitives';
  import { untrack } from 'svelte';

  import TextInput from '../components/text-input.svelte';
  import { problemOf } from '../lib/api';
  import { heldApi } from '../lib/host';
  import { partLabel, type Bed } from '../lib/types';

  let { bed, ondone, large = false }: { bed: Bed; ondone: () => void; large?: boolean } = $props();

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
  <ul class="flex flex-col gap-1.5">
    {#each reviewed as p (p.part_id)}
      {@const k = `${p.request_id}/${p.part_id}`}
      <li>
        <label
          class={[
            'flex cursor-pointer items-center gap-3 rounded-input border px-3 transition-colors',
            large ? 'py-3 text-base' : 'py-2 text-sm',
            reprint[k] ? 'border-destructive bg-destructive/10' : 'border-border hover:bg-muted',
          ]}
        >
          <Checkbox checked={!!reprint[k]} onCheckedChange={(on: boolean) => (reprint[k] = on)} class={large ? 'size-5' : ''} />
          <span class="min-w-0 flex-1">
            <span class="font-medium">{partLabel(p)}</span>
            <span class="text-muted-foreground"> · {p.label} {p.requester}</span>
          </span>
          {#if bed.objects?.some((o) => o.cancelled && o.name === p.object)}
            <Badge variant="destructive" size="sm">cancelled on the printer</Badge>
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
