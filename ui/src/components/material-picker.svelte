<!--
  An ordered choice of materials: the first choice, then backups. Pressing a
  pill adds it at the end; the chosen ones read 1, 2, 3 and can move or go.
-->
<script lang="ts">
  import { Button, Chip, ListingSearch } from '@prusa/connect-ui/primitives';
  import ArrowUpIcon from '@lucide/svelte/icons/arrow-up';
  import XIcon from '@lucide/svelte/icons/x';

  import { fuzzyMatch } from '../lib/fuzzy';
  import { materialLabel, type Choice } from '../lib/types';
  import MaterialPill from './material-pill.svelte';

  let {
    value,
    choices,
    backups = 3,
    onchange,
  }: { value: string[]; choices: Choice[]; backups?: number; onchange: (next: string[]) => void } = $props();

  const byName = $derived(new Map(choices.map((c) => [c.name, c])));
  const full = $derived(value.length >= backups + 1);

  // A long list gets a search box and the material types as filters.
  const MANY = 12;
  let query = $state('');
  let type = $state('');
  const types = $derived([...new Set(choices.map((c) => c.type).filter((t): t is string => !!t))].sort());
  const shown = $derived.by(() => {
    return choices.filter(
      (c) =>
        value.includes(c.name) ||
        ((!type || c.type === type) && fuzzyMatch(query, `${c.label ?? ''} ${c.name} ${c.type ?? ''}`)),
    );
  });

  const add = (name: string) => {
    if (value.includes(name) || full) return;
    onchange([...value, name]);
  };

  const remove = (i: number) => onchange(value.filter((_, j) => j !== i));

  const raise = (i: number) => {
    if (i === 0) return;
    const next = [...value];
    [next[i - 1], next[i]] = [next[i]!, next[i - 1]!];
    onchange(next);
  };
</script>

<div class="flex flex-col gap-3">
  {#if value.length}
    <ol class="flex flex-wrap gap-2" aria-label="Chosen materials, first choice first">
      {#each value as name, i (name)}
        {@const label = materialLabel(name, byName.get(name))}
        <li class="flex items-center gap-0.5">
          <MaterialPill {name} choice={byName.get(name)} order={i + 1} />
          {#if i > 0}
            <Button variant="ghost" size="icon-sm" label="Make {label} choice {i}" onclick={() => raise(i)}>
              <ArrowUpIcon aria-hidden="true" />
            </Button>
          {/if}
          <Button variant="ghost" size="icon-sm" label="Remove {label}" onclick={() => remove(i)}>
            <XIcon aria-hidden="true" />
          </Button>
        </li>
      {/each}
    </ol>
  {/if}

  {#if choices.length > MANY}
    <div class="flex flex-wrap items-center gap-2">
      <ListingSearch class="w-full @md:min-w-72 @md:flex-1" value={query} onValue={(next) => (query = next)} label="Search the materials" placeholder="Search name, brand or type" />
      <div class="flex flex-wrap gap-1" role="group" aria-label="Material type">
        <Chip selected={type === ''} onclick={() => (type = '')}>All</Chip>
        {#each types as t (t)}
          <Chip selected={type === t} onclick={() => (type = type === t ? '' : t)}>{t}</Chip>
        {/each}
      </div>
    </div>
  {/if}

  <div class="flex max-h-72 flex-wrap gap-1.5 overflow-y-auto" role="group" aria-label="Materials to choose from">
    {#if shown.length === 0}<p class="text-sm text-muted-foreground">No material matches.</p>{/if}
    {#each shown as choice (choice.name)}
      {@const taken = value.includes(choice.name)}
      <MaterialPill name={choice.name} {choice} selected={taken} disabled={taken || full} onclick={() => add(choice.name)} />
    {/each}
  </div>
  <p class="text-xs text-muted-foreground">
    {value.length === 0 ? 'Press a material for the first choice.' : full ? 'All choices taken.' : `Press another for backup ${value.length}.`}
  </p>
</div>
