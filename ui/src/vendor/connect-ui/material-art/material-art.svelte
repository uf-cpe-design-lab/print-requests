<!--
  A material drawn as a filament spool or a resin bottle, painted in the
  material's colour. It stands for a material that has no photo, such as in a
  photo's place while the photo loads or after it fails.

  Each drawing comes with dark outlines for the light theme and with light
  grey outlines for the dark theme, and the theme shows one of the two, unless
  the drawing sits on a surface that stays light. The dark theme's outlines
  are a light grey rather than white, which at list size outshone the colour. The colour reaches the drawing through a custom
  property, being a value from data.
-->
<script lang="ts">
  import { t } from '../i18n';
  import BottleDark from './bottle-dark.svelte';
  import BottleLight from './bottle-light.svelte';
  import SpoolDark from './spool-dark.svelte';
  import SpoolLight from './spool-light.svelte';
  import type { MaterialArtProps } from './types';

  let {
    materialClass = 'FFF',
    colorRgba,
    label,
    surface = 'theme',
    class: className,
  }: MaterialArtProps = $props();

  const resin = $derived(materialClass === 'SLA');
  const name = $derived(
    label ??
      t(
        resin
          ? 'primitives.materialArt.resin'
          : 'primitives.materialArt.filament',
      ),
  );
  const colour = $derived(colorRgba ?? 'var(--muted-foreground)');
</script>

<span
  role="img"
  aria-label={name}
  data-slot="material-art"
  data-kind={resin ? 'resin' : 'filament'}
  class={['inline-block shrink-0', className]}
  style:--material-colour={colour}
>
  <span class={['block size-full', surface === 'theme' && 'dark:hidden']}>
    {#if resin}<BottleLight />{:else}<SpoolLight />{/if}
  </span>
  {#if surface === 'theme'}
    <span class="hidden size-full dark:block">
      {#if resin}<BottleDark />{:else}<SpoolDark />{/if}
    </span>
  {/if}
</span>
