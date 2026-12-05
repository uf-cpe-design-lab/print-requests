<!--
  The colour of a filament.

  A dashed, unfilled box says that no colour is known, rather than a plausible
  grey a reader would take for a colour.

  Colour is never the only carrier (WCAG 1.4.1). The box's accessible name is
  the colour's own name, and the row beside it spells out the material.

  With a photo, the box is the trigger of a tooltip that shows it. The box
  stays an image with the colour's name; the photo is the tooltip's content,
  so a screen reader hears the colour, then the photo's description. A box
  that is not focusable, inside a button or a link, shows it on hover alone.
  A photo that fails to load leaves a spool in the colour and "No photo".
-->
<script lang="ts">
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@prusa/connect-ui/primitives';

  import { t } from '../i18n';
  import MaterialPhoto from './material-photo.svelte';
  import type { MaterialSwatchProps } from './types';

  let {
    material,
    photo,
    focusable = true,
    class: className,
  }: MaterialSwatchProps = $props();

  const BOX = 'block shrink-0 overflow-hidden rounded-sm border border-border';

  const known = $derived(material.colorRgba !== undefined);
  const fill = $derived.by(() => {
    const rgba = material.colorRgba;
    return rgba === undefined ? undefined : `background-color: ${rgba};`;
  });
  const label = $derived(
    known
      ? (material.colorName ?? t('primitives.materialSwatch.colour'))
      : t('primitives.materialSwatch.noColour'),
  );
</script>

{#snippet box(props: Record<string, unknown>)}
  <!-- A colour from data, so it reaches the DOM through `style`. A computed
       class would not compile. -->
  <span
    {...props}
    role="img"
    data-slot="material-swatch"
    aria-label={label}
    title={photo ? undefined : label}
    class={[
      BOX,
      className,
      !known && 'border-dashed bg-muted',
      photo &&
        focusable &&
        'outline-none focus-visible:ring-2 focus-visible:ring-ring',
    ]}
    style={fill}
  ></span>
{/snippet}

{#if photo}
  <TooltipProvider delayDuration={150}>
    <Tooltip>
      <TooltipTrigger>
        {#snippet child({ props }: { props: Record<string, unknown> })}
          {@render box({ ...props, tabindex: focusable ? 0 : -1 })}
        {/snippet}
      </TooltipTrigger>
      <TooltipContent sideOffset={4}>
        {#key photo}
          <MaterialPhoto
            {photo}
            name={material.name}
            colorRgba={material.colorRgba}
          />
        {/key}
      </TooltipContent>
    </Tooltip>
  </TooltipProvider>
{:else}
  {@render box({})}
{/if}
