<!--
  A part's name, cut short with an ellipsis when it does not fit. Hovering or
  focusing it shows the part's model in 3D, read once and kept for the page.
  onhover tells the caller which part the pointer is on, so a bed map can
  light up its object.
-->
<script module lang="ts">
  import type { PreviewMesh } from '../lib/types';

  // One read per file for the whole page, however many times it is hovered.
  const meshes = new Map<string, Promise<PreviewMesh>>();
</script>

<script lang="ts">
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@prusa/connect-ui/primitives';
  import type { ClassValue } from 'svelte/elements';

  import { heldApi } from '../lib/host';
  import { ModelViewer } from '../vendor/connect-ui';

  let {
    name,
    requestId,
    fileId = undefined,
    colour = undefined,
    class: className = undefined,
    onhover = undefined,
    side = 'right',
  }: {
    name: string;
    requestId: string;
    fileId?: string | undefined;
    colour?: string | undefined;
    class?: ClassValue;
    onhover?: ((on: boolean) => void) | undefined;
    /** Where the preview opens. Beside the name, so the names above stay in reach. */
    side?: 'top' | 'right' | 'bottom' | 'left';
  } = $props();

  let open = $state(false);
  let mesh = $state<PreviewMesh | undefined>(undefined);
  let problem = $state<string | undefined>(undefined);

  $effect(() => {
    if (!open || !fileId || mesh || problem) return;
    const key = `${requestId}/${fileId}`;
    let read = meshes.get(key);
    if (!read) {
      read = heldApi().fileMesh(requestId, fileId);
      meshes.set(key, read);
      read.catch(() => meshes.delete(key));
    }
    read.then((answer) => (mesh = answer)).catch(() => (problem = 'No preview of this part.'));
  });

  const enter = () => onhover?.(true);
  const leave = () => onhover?.(false);
</script>

{#if fileId}
  <TooltipProvider delayDuration={250}>
    <Tooltip bind:open>
      <TooltipTrigger>
        {#snippet child({ props }: { props: Record<string, unknown> })}
          <!-- A name is focusable only to show its model, as a tooltip trigger. -->
          <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
          <span
            {...props}
            tabindex="0"
            class={['min-w-0 cursor-default truncate rounded-sm leading-normal focus-visible:outline-2 focus-visible:outline-ring', className]}
            onpointerenter={(e: PointerEvent) => {
              (props.onpointerenter as ((e: PointerEvent) => void) | undefined)?.(e);
              enter();
            }}
            onpointerleave={(e: PointerEvent) => {
              (props.onpointerleave as ((e: PointerEvent) => void) | undefined)?.(e);
              leave();
            }}
            onfocusin={enter}
            onfocusout={leave}>{name}</span
          >
        {/snippet}
      </TooltipTrigger>
      <TooltipContent {side} align="start" sideOffset={8} class="p-1">
        <div class="flex w-52 flex-col gap-1">
          <ModelViewer
            class="h-40 w-full rounded-sm bg-background"
            label={name}
            {mesh}
            colour={colour?.slice(0, 7)}
            loading={!mesh && !problem}
            error={problem}
          />
          <span class="truncate px-1 pb-0.5">{name}</span>
        </div>
      </TooltipContent>
    </Tooltip>
  </TooltipProvider>
{:else}
  <span
    class={['min-w-0 truncate leading-normal', className]}
    title={name}
    role="presentation"
    onpointerenter={enter}
    onpointerleave={leave}>{name}</span
  >
{/if}
