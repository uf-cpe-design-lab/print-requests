<!--
  A model in 3D: a small viewer that reads the preview once it is on screen,
  the model's size under it, and a button that opens a large viewer.
-->
<script lang="ts">
  import ExpandIcon from '@lucide/svelte/icons/expand';
  import {
    Button,
    Dialog,
    DialogContent,
    DialogDescription,
    DialogHeader,
    DialogTitle,
  } from '@prusa/connect-ui/primitives';
  import { ModelViewer } from '../vendor/connect-ui';

  import { get } from '../lib/api';
  import type { PreviewMesh } from '../lib/types';

  let { url, label, colour = undefined }: { url: string; label: string; colour?: string | undefined } = $props();

  let mesh = $state<PreviewMesh | undefined>(undefined);
  let problem = $state<string | undefined>(undefined);
  let started = false;
  let large = $state(false);

  // Read when the box first comes on screen, so a long list of files does not
  // read every model at once.
  const watch = (node: HTMLElement) => {
    const observer = new IntersectionObserver((entries) => {
      if (started || !entries.some((e) => e.isIntersecting)) return;
      started = true;
      observer.disconnect();
      get<PreviewMesh>(url)
        .then((answer) => (mesh = answer))
        .catch((error: unknown) => (problem = error instanceof Error ? error.message : String(error)));
    });
    observer.observe(node);

    return () => observer.disconnect();
  };

  const tint = $derived(colour ? colour.slice(0, 7) : undefined);
  const size = $derived(mesh ? `${Math.round(mesh.bounds.x)} × ${Math.round(mesh.bounds.y)} × ${Math.round(mesh.bounds.z)} mm` : '');
</script>

<div class="flex w-full shrink-0 flex-col gap-1 sm:w-48" {@attach watch}>
  <ModelViewer class="h-40 w-full" {label} {mesh} colour={tint} loading={!mesh && !problem} error={problem} />
  <div class="flex min-h-8 items-center justify-between gap-2 text-xs text-muted-foreground">
    <span class="whitespace-nowrap">{size}</span>
    {#if mesh}
      <Button variant="ghost" size="icon-sm" label="Enlarge {label}" onclick={() => (large = true)}>
        <ExpandIcon aria-hidden="true" />
      </Button>
    {/if}
  </div>
</div>

<Dialog bind:open={large}>
  <DialogContent class="max-w-4xl">
    <DialogHeader>
      <DialogTitle>{label}</DialogTitle>
      <DialogDescription>{size}. Drag to turn, scroll or pinch to zoom.</DialogDescription>
    </DialogHeader>
    {#if large}
      <ModelViewer class="h-[min(70vh,40rem)] w-full" {label} {mesh} colour={tint} />
    {/if}
  </DialogContent>
</Dialog>
