<!--
  One material as a pill: its colour, its name and its type.

  The swatch is the library's MaterialSwatch, so a material with no known
  colour keeps the dashed box. An entry that stands for no material in
  particular, such as "No preference", draws no swatch.

  A pill with an onclick is a toggle button, for a picker. With a photo, the
  whole pill is the trigger of the photo's tooltip, so it opens on hover and
  on keyboard focus of the pill rather than of a 16 px box. The swatch inside
  then takes no focus of its own and carries no tooltip, so no focusable
  element sits inside another and only one tooltip opens.

  The accessible name is the label and the type, and the place in an ordered
  choice when there is one. The visible text says the same, so the name holds
  what a person sees (WCAG 2.5.3).
-->
<script lang="ts">
  import { t } from '../i18n';
  import { Badge, Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@prusa/connect-ui/primitives';
  import MaterialSwatch from '../material-swatch/material-swatch.svelte';
  import MaterialPhoto from '../material-swatch/material-photo.svelte';
  import type { MaterialPillPressProps, MaterialPillProps } from './types';

  let {
    material,
    label,
    photo,
    order,
    swatch = true,
    size = 'md',
    shape = 'badge',
    onclick,
    selected = false,
    disabled = false,
    child,
    class: className,
  }: MaterialPillProps = $props();

  // An entry with no material carries a label; the types require one.
  const text = $derived(label ?? material?.name ?? '');
  const pressable = $derived(onclick !== undefined || child !== undefined);
  const drawsSwatch = $derived(swatch && material !== undefined);
  // The root carries the name, so the parts inside are not read twice.
  const labelled = $derived(pressable || photo !== undefined);

  const named = $derived(
    material?.type
      ? t('primitives.materialPill.typed', { label: text, type: material.type })
      : text,
  );
  const name = $derived(
    order === undefined
      ? named
      : t('primitives.materialPill.ordered', { order, name: named }),
  );

  const classes = $derived([
    'inline-flex max-w-full min-w-0 items-center border bg-card text-foreground',
    shape === 'round' ? 'rounded-full' : 'rounded-badge',
    size === 'sm'
      ? 'gap-1 py-px ps-0.5 pe-1.5 text-xs'
      : 'gap-1.5 py-0.5 ps-1 pe-2 text-sm',
    !drawsSwatch && (size === 'sm' ? 'ps-1.5' : 'ps-2'),
    shape === 'round' && (size === 'sm' ? 'pe-2' : 'pe-2.5'),
    pressable &&
      'cursor-pointer outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background disabled:cursor-default disabled:text-disabled-foreground',
    pressable && selected
      ? 'border-selected bg-selected text-selected-foreground'
      : 'border-border',
    pressable && !selected && !disabled && 'hover:bg-accent',
    !pressable &&
      photo &&
      'outline-none focus-visible:ring-2 focus-visible:ring-ring',
    className,
  ]);

  const press: MaterialPillPressProps = $derived({
    class: classes,
    'aria-label': name,
    'aria-pressed': selected,
    disabled,
    'data-slot': 'material-pill',
  });
</script>

{#snippet content()}
  {#if order !== undefined}
    <span
      aria-hidden={labelled ? 'true' : undefined}
      class="font-medium text-muted-foreground tabular-nums"
      data-slot="material-pill-order">{order}</span
    >
  {/if}
  {#if drawsSwatch && material}
    <!-- The pill holds the photo, so the swatch draws only the colour. -->
    <MaterialSwatch
      class={[
        size === 'sm' ? 'size-3' : 'size-4',
        shape === 'round' && 'rounded-full',
      ]}
      {material}
      focusable={false}
    />
  {/if}
  <span class="min-w-0 truncate" data-slot="material-pill-label">{text}</span>
  {#if material?.type}
    <Badge variant="outline" size="sm" mono class="shrink-0"
      >{material.type}</Badge
    >
  {/if}
{/snippet}

{#snippet root(props: Record<string, unknown>)}
  {#if child}
    {@render child({
      props: { ...props, ...press },
      content,
    })}
  {:else if onclick !== undefined}
    <button
      type="button"
      {...props}
      {...press}
      onclick={(event: MouseEvent) => {
        // The tooltip's trigger may listen too; both run.
        (props.onclick as ((event: MouseEvent) => void) | undefined)?.(event);
        onclick();
      }}
    >
      {@render content()}
    </button>
  {:else}
    <!-- A static pill is focusable only to show its photo. A group with a
         name reads as one item and carries the name a button would. -->
    <span
      {...props}
      data-slot="material-pill"
      role={photo ? 'group' : undefined}
      aria-label={photo ? name : undefined}
      class={classes}
    >
      {@render content()}
    </span>
  {/if}
{/snippet}

{#if photo}
  <TooltipProvider delayDuration={150}>
    <Tooltip>
      <TooltipTrigger>
        {#snippet child({ props }: { props: Record<string, unknown> })}
          {@render root(pressable ? props : { ...props, tabindex: 0 })}
        {/snippet}
      </TooltipTrigger>
      <TooltipContent sideOffset={4}>
        {#key photo}
          <MaterialPhoto
            {photo}
            name={material?.name ?? text}
            colorRgba={material?.colorRgba}
          />
        {/key}
      </TooltipContent>
    </Tooltip>
  </TooltipProvider>
{:else}
  {@render root({})}
{/if}
