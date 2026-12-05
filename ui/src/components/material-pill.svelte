<!--
  One material as the library's MaterialPill, with this module's names: the
  kept name, the material as the Materials extension describes it, and its
  catalogue photo served by this module.
-->
<script lang="ts">
  import { MaterialPill } from '@prusa/connect-ui/primitives';
  import type { ClassValue } from 'svelte/elements';

  import { heldApi } from '../lib/host';
  import { ANY_MATERIAL, materialLabel, type Choice } from '../lib/types';

  let {
    name,
    choice = undefined,
    order = undefined,
    selected = undefined,
    disabled = undefined,
    onclick = undefined,
    class: className = undefined,
  }: {
    name: string;
    choice?: Choice | undefined;
    order?: number | undefined;
    selected?: boolean | undefined;
    disabled?: boolean | undefined;
    onclick?: (() => void) | undefined;
    class?: ClassValue | undefined;
  } = $props();

  const api = heldApi();
  const label = $derived(materialLabel(name, choice));
  const photo = $derived(choice?.photo && choice.id ? api.imageUrl(choice.id) : undefined);
</script>

<MaterialPill
  material={{ name: label, colorRgba: choice?.color || undefined, type: choice?.type || undefined }}
  {label}
  {photo}
  {order}
  {selected}
  {disabled}
  {onclick}
  swatch={name !== ANY_MATERIAL}
  class={className}
/>
