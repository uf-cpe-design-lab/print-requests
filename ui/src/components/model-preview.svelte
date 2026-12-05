<!--
  A file's model in 3D: a small viewer that reads the preview once it is on
  screen, the model's size under it, and a button that opens a large viewer.
-->
<script lang="ts">
  import {
    Button,
    Dialog,
    DialogContent,
    DialogDescription,
    DialogHeader,
    DialogTitle,
  } from '@prusa/connect-ui/primitives';
  import { ModelViewer } from '../vendor/connect-ui';
  import ExpandIcon from '@lucide/svelte/icons/expand';

  import { problemOf } from '../lib/api';
  import { sizeLine, type PreviewMesh } from '../lib/types';

  let {
    load,
    label,
    colour = undefined,
  }: { load: () => Promise<PreviewMesh>; label: string; colour?: string | undefined } = $props();

  let mesh = $state<PreviewMesh | undefined>(undefined);
  let problem = $state<string | undefined>(undefined);
  let started = $state(false);
  let large = $state(false);

  // The preview is read when the box first comes on screen, so a long list
  // of files does not read every model at once.
  const watch = (node: HTMLElement) => {
    const observer = new IntersectionObserver((entries) => {
      if (!entries.some((e) => e.isIntersecting) || started) return;
      started = true;
      observer.disconnect();
      load()
        .then((answer) => (mesh = answer))
        .catch((error: unknown) => (problem = problemOf(error)));
    });
    observer.observe(node);

    return () => observer.disconnect();
  };

  const tint = $derived(colour ? colour.slice(0, 7) : undefined);
</script>

<div class="flex w-full shrink-0 flex-col gap-1 @md:w-56" {@attach watch}>
  <ModelViewer class="h-44 w-full" {label} {mesh} colour={tint} loading={!mesh && !problem} error={problem} />
  <div class="flex items-center justify-between gap-2 text-xs text-muted-foreground">
    <span class="whitespace-nowrap">{mesh ? sizeLine(mesh.bounds) : ''}</span>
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
      <DialogDescription>
        {mesh ? sizeLine(mesh.bounds) : ''}{mesh?.simplified
          ? ` · shown with ${(mesh.triangles.length / 3).toLocaleString()} of ${mesh.triangles_total.toLocaleString()} triangles`
          : ''}. Drag to turn, scroll to zoom.
      </DialogDescription>
    </DialogHeader>
    {#if large}
      <ModelViewer class="h-[min(70vh,40rem)] w-full" {label} {mesh} colour={tint} />
    {/if}
  </DialogContent>
</Dialog>
