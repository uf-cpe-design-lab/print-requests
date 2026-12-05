<!--
  The material of a part: a first choice, then backups staff may use when it
  runs out. Each material is a pill with its colour and type; the picked ones
  stand above in order, numbered, and can be moved earlier or removed.
-->
<script lang="ts">
  import ArrowUpIcon from '@lucide/svelte/icons/arrow-up';
  import XIcon from '@lucide/svelte/icons/x';
  import {
    Badge,
    Button,
    Chip,
    Input,
  } from '@prusa/connect-ui/primitives';
  import { MaterialPill, MaterialSwatch } from '../vendor/connect-ui';

  import { fuzzyMatch } from '../lib/fuzzy';
  import type { Material } from '../lib/types';

  let {
    id,
    materials,
    anyName,
    value,
    limit,
    onchange,
  }: {
    id: string;
    materials: Material[];
    anyName: string;
    value: string[];
    limit: number;
    onchange: (value: string[]) => void;
  } = $props();

  let query = $state('');
  let type = $state('');
  let expanded = $state(false);
  const FEW = 12;

  const byName = $derived(new Map(materials.map((m) => [m.name, m])));
  const offered = $derived(materials.filter((m) => m.in_stock));
  const types = $derived([...new Set(offered.map((m) => m.type).filter((t): t is string => !!t))].sort());
  const shown = $derived(
    offered.filter(
      (m) =>
        !value.includes(m.name) &&
        (m.name === anyName ||
          ((!type || m.type === type) && fuzzyMatch(query, `${m.label ?? ''} ${m.name} ${m.type ?? ''}`))),
    ),
  );
  const full = $derived(value.length >= limit);
  const filtering = $derived(!!query.trim() || !!type);
  const visible = $derived(expanded || filtering ? shown : shown.slice(0, FEW));

  const swatch = (m: Material | undefined, name: string) => ({
    name,
    colorRgba: m?.color || undefined,
    colorName: m?.color ? name : undefined,
  });

  const imageOf = (m: Material | undefined) => (m?.photo && m.id ? `/material-images/${encodeURIComponent(m.id)}` : '');
  const labelOf = (name: string) => byName.get(name)?.label || name;

  function pick(name: string) {
    if (full || value.includes(name)) return;
    onchange([...value, name]);
  }

  function drop(index: number) {
    onchange(value.filter((_, i) => i !== index));
  }

  function earlier(index: number) {
    if (index === 0) return;
    const next = [...value];
    [next[index - 1], next[index]] = [next[index]!, next[index - 1]!];
    onchange(next);
  }
</script>

{#snippet pill(m: Material)}
  <MaterialPill
    material={{ name: m.label || m.name, colorRgba: m.color || undefined, type: m.type || undefined }}
    label={m.label || m.name}
    photo={imageOf(m) || undefined}
    swatch={m.name !== anyName}
    onclick={() => pick(m.name)}
  />
{/snippet}

<div {id} class="flex flex-col gap-3">
  {#if value.length > 0}
    <ol class="flex flex-col gap-1.5" aria-label="Chosen materials, in order">
      {#each value as name, index (name)}
        {@const m = byName.get(name)}
        <li class="flex items-center gap-2 rounded-md border border-border bg-card px-2 py-1.5">
          <span class="w-16 shrink-0 text-xs whitespace-nowrap text-muted-foreground">{index === 0 ? '1st' : `Backup ${index}`}</span>
          {#if name === anyName}
            <span class="size-4 shrink-0 rounded-sm bg-[conic-gradient(red,yellow,lime,aqua,blue,magenta,red)]"></span>
          {:else}
            <MaterialSwatch class="size-5" material={swatch(m, labelOf(name))} photo={imageOf(m) || undefined} />
          {/if}
          <span class="min-w-0 flex-1 truncate text-sm">{labelOf(name)}</span>
          {#if imageOf(m)}
            <img src={imageOf(m)} alt="" class="size-8 shrink-0 rounded-sm border border-border bg-white object-contain" loading="lazy" />
          {/if}
          {#if m?.type}<Badge size="sm" variant="outline">{m.type}</Badge>{/if}
          {#if index > 0}
            <Button size="icon-sm" variant="ghost" label="Move {labelOf(name)} earlier" onclick={() => earlier(index)}>
              <ArrowUpIcon />
            </Button>
          {/if}
          <Button size="icon-sm" variant="ghost" label="Remove {labelOf(name)}" onclick={() => drop(index)}>
            <XIcon />
          </Button>
        </li>
      {/each}
    </ol>
  {/if}

  {#if full}
    <p class="text-xs text-muted-foreground">
      {limit === 1 ? 'Remove the material to choose another.' : `That is a first choice and ${limit - 1} backups, the most this form takes.`}
    </p>
  {:else}
    <p class="text-xs text-muted-foreground">
      {value.length === 0 ? 'Pick your first choice.' : 'Pick a backup, or leave it at that.'}
    </p>
    {#if offered.length > 8}
      <div class="flex flex-wrap items-center gap-2">
        <Input size="sm" class="w-full sm:min-w-72 sm:flex-1" placeholder="Search name, brand or type" aria-label="Search materials" value={query} oninput={(e) => (query = e.currentTarget.value)} />
        <div class="flex flex-wrap gap-1" role="group" aria-label="Material type">
          <Chip selected={type === ''} onclick={() => (type = '')}>All</Chip>
          {#each types as t (t)}
            <Chip selected={type === t} onclick={() => (type = type === t ? '' : t)}>{t}</Chip>
          {/each}
        </div>
      </div>
    {/if}
    <div class="flex flex-wrap gap-1.5">
      {#each visible as m (m.name)}
        {@render pill(m)}
      {:else}
        <p class="text-sm text-muted-foreground">No material matches.</p>
      {/each}
      {#if filtering}
        <p class="w-full text-xs text-muted-foreground">{shown.length} of {offered.length} match.</p>
      {/if}
      {#if !filtering && shown.length > FEW}
        <Button size="sm" variant="ghost" onclick={() => (expanded = !expanded)}>
          {expanded ? 'Show fewer' : `Show all ${shown.length}`}
        </Button>
      {/if}
    </div>
  {/if}
</div>
