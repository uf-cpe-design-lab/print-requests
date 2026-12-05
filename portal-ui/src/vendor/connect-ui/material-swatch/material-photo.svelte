<!--
  The photo of a filament inside a tooltip, or the material drawn as a spool
  in its colour when no photo can be shown.

  The drawing stands in while the photo loads and stays when the photo fails,
  so the tooltip never shows the browser's broken-image icon. A failed photo
  adds the words "No photo" under the drawing. The photo's alt text and the
  drawing's name both name the material, so a screen reader hears what the
  box stands for either way. A caller keys it by the photo, so another photo
  starts again from the drawing.
-->
<script lang="ts">
  import { t } from '../i18n';
  import MaterialArt from '../material-art/material-art.svelte';

  let {
    photo,
    name,
    colorRgba,
  }: {
    /** The address of the photo. */
    photo: string;
    /** The material, for the alt text and the drawing's name. */
    name: string;
    /** The filament's colour, which tints the drawing. */
    colorRgba?: string | undefined;
  } = $props();

  let loaded = $state(false);
  let failed = $state(false);
</script>

<span
  class="relative flex size-48 flex-col items-center justify-center gap-2 rounded-xs bg-white"
  data-slot="material-swatch-photo-box"
>
  {#if !loaded}
    <!-- While the photo loads, the photo's alt text names it, so the drawing
         is hidden from a screen reader until the photo has failed. -->
    <span
      class="contents"
      aria-hidden={failed ? undefined : 'true'}
      data-slot="material-swatch-art"
    >
      <MaterialArt class="size-28" {colorRgba} label={name} surface="light" />
    </span>
    {#if failed}
      <span class="text-xs text-black/60" data-slot="material-swatch-no-photo">
        {t('primitives.materialSwatch.noPhoto')}
      </span>
    {/if}
  {/if}
  {#if !failed}
    <img
      src={photo}
      alt={t('primitives.materialSwatch.photo', { name })}
      data-slot="material-swatch-photo"
      class={[
        'size-48 rounded-xs object-contain',
        loaded ? 'static' : 'absolute inset-0 opacity-0',
      ]}
      decoding="async"
      onload={() => (loaded = true)}
      onerror={() => (failed = true)}
    />
  {/if}
</span>
