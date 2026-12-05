<!--
  One model in 3D. Dragging turns it, the wheel or a pinch brings it nearer,
  and the arrow keys, + and -, and 0 or Home do the same from the keyboard.

  The WebGL code is imported when the first model is drawn, so a page that
  never shows one never loads it. Where the browser has no WebGL, the box
  says so and calls `onunavailable`.

  The keys go to a box around the canvas: a canvas the keyboard reaches is
  read as a control, and a control cannot be named as a view. The
  application role hands the arrow keys to the box.
-->
<script lang="ts">
  import RotateCcwIcon from '@lucide/svelte/icons/rotate-ccw';

  import { t } from '../i18n';
  import { Button, Skeleton } from '@prusa/connect-ui/primitives';
  import type { ModelViewerProps, ViewerRgb as Rgb } from './types';
  import type { Viewer } from './viewer';

  let {
    mesh,
    label,
    colour,
    loading = false,
    error,
    onunavailable,
    class: className,
  }: ModelViewerProps = $props();

  let viewer = $state<Viewer | undefined>(undefined);
  let unavailable = $state(false);

  const STEP = 0.15;
  const ZOOM = 1.2;

  const empty = $derived(mesh?.triangles.length === 0);
  const drawable = $derived(
    !loading &&
      error === undefined &&
      mesh !== undefined &&
      !empty &&
      !unavailable,
  );

  // Starts the viewer on the canvas once its code is in, and lets go of it
  // when the canvas leaves or the model changes. This reaches the DOM and an
  // external renderer, which is what an attachment is for.
  const draw = (canvas: HTMLCanvasElement) => {
    const model = mesh;
    const tint = colour;
    let made: Viewer | undefined;
    let gone = false;
    const observer = new ResizeObserver(() => made?.resize());

    void import('./viewer').then(({ createViewer, liftDark, rgbOf }) => {
      if (gone || model === undefined) return;
      const fallback: Rgb = (tint === undefined ? undefined : rgbOf(tint)) ??
        rgbOf(
          getComputedStyle(canvas).getPropertyValue('--muted-foreground'),
        ) ?? [0.6, 0.6, 0.6];
      made = createViewer(canvas, {
        vertices: model.vertices,
        triangles: model.triangles,
        parts: (model.parts.length > 0
          ? model.parts
          : [{ triangles: model.triangles.length / 3 }]
        ).map((part) => ({
          triangles: part.triangles,
          colour: liftDark(part.colour ?? fallback),
        })),
      });
      if (made === undefined) {
        unavailable = true;
        onunavailable?.();

        return;
      }
      viewer = made;
      observer.observe(canvas);
    });

    return () => {
      gone = true;
      observer.disconnect();
      made?.destroy();
      viewer = undefined;
    };
  };

  const onKey = (event: KeyboardEvent): void => {
    const moves: Record<string, () => void> = {
      ArrowLeft: () => viewer?.turn(STEP, 0),
      ArrowRight: () => viewer?.turn(-STEP, 0),
      ArrowUp: () => viewer?.turn(0, STEP),
      ArrowDown: () => viewer?.turn(0, -STEP),
      '+': () => viewer?.zoom(ZOOM),
      '=': () => viewer?.zoom(ZOOM),
      '-': () => viewer?.zoom(1 / ZOOM),
      '0': () => viewer?.reset(),
      Home: () => viewer?.reset(),
    };
    const move = moves[event.key];
    if (move === undefined) return;
    event.preventDefault();
    move();
  };
</script>

<div
  data-slot="model-viewer"
  class={[
    'rounded-card relative min-h-24 overflow-hidden bg-surface',
    className,
  ]}
>
  {#if loading}
    <Skeleton
      class="size-full"
      aria-label={t('primitives.modelViewer.loading')}
    />
  {:else if error !== undefined || empty || unavailable || mesh === undefined}
    <p
      data-slot="model-viewer-message"
      class="flex size-full items-center justify-center p-4 text-center text-sm text-muted-foreground"
    >
      {error ??
        (unavailable
          ? t('primitives.modelViewer.unavailable')
          : t('primitives.modelViewer.empty'))}
    </p>
  {:else}
    <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
    <div
      class="size-full outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset"
      role="application"
      aria-roledescription={t('primitives.modelViewer.viewer')}
      aria-label={label}
      title={t('primitives.modelViewer.hint')}
      tabindex="0"
      onkeydown={onKey}
    >
      {#key mesh}
        {#key colour}
          <canvas
            class="block size-full cursor-grab touch-none active:cursor-grabbing"
            aria-hidden="true"
            {@attach draw}
          ></canvas>
        {/key}
      {/key}
    </div>
    {#if viewer !== undefined && drawable}
      <Button
        variant="ghost"
        size="icon-sm"
        class="absolute end-1 inset-bs-1"
        label={t('primitives.modelViewer.reset')}
        onclick={() => viewer?.reset()}
      >
        <RotateCcwIcon aria-hidden="true" />
      </Button>
    {/if}
  {/if}
</div>
