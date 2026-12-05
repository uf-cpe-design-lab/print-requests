<!--
  The bed seen from above, with each object of its G-code where the slicer put
  it: its number on the printer, its part's colour, and a cross once the
  printer skipped it. Hovering an object or its part lights both up, so staff
  cancel the right one. Clicking an object picks it.
-->
<script module lang="ts">
  export interface MapObject {
    id: number;
    name: string;
    polygon?: [number, number][];
    /** What the object is, such as "#0018 bracket", else its name. */
    label?: string;
    colour?: string;
    cancelled?: boolean;
    /** A part the module no longer prints, dropped or put back. */
    off?: boolean;
    /** Ticked by staff, such as for a reprint in a review: drawn red. */
    marked?: boolean;
  }
</script>

<script lang="ts">
  let {
    objects,
    bed = undefined,
    highlight = undefined,
    onhover = undefined,
    onpick = undefined,
    class: className = undefined,
  }: {
    objects: MapObject[];
    bed?: [number, number][] | undefined;
    highlight?: number | undefined;
    onhover?: ((id: number | undefined) => void) | undefined;
    onpick?: ((id: number) => void) | undefined;
    class?: string | undefined;
  } = $props();

  const drawn = $derived(objects.filter((o) => (o.polygon?.length ?? 0) >= 3));
  const outline = $derived(bed && bed.length >= 3 ? bed : undefined);

  // The area shown: the bed, else the objects with a margin.
  const box = $derived.by(() => {
    const points = outline ?? drawn.flatMap((o) => o.polygon!);
    if (points.length === 0) return { x: 0, y: 0, w: 1, h: 1 };
    const xs = points.map((p) => p[0]);
    const ys = points.map((p) => p[1]);
    const pad = outline ? 0 : 10;
    const x = Math.min(...xs) - pad;
    const y = Math.min(...ys) - pad;
    return { x, y, w: Math.max(...xs) - x + pad, h: Math.max(...ys) - y + pad };
  });

  // The slicer's y grows to the back of the bed; the screen's grows down.
  const flip = (p: [number, number]) => `${p[0]},${box.y + box.h - (p[1] - box.y)}`;
  const path = (points: [number, number][]) => points.map(flip).join(' ');

  const centre = (points: [number, number][]): [number, number] => {
    const xs = points.map((p) => p[0]);
    const ys = points.map((p) => p[1]);
    return [(Math.min(...xs) + Math.max(...xs)) / 2, (Math.min(...ys) + Math.max(...ys)) / 2];
  };

  const scale = $derived(Math.max(box.w, box.h) / 100);
  const grid = $derived.by(() => {
    const lines: number[] = [];
    for (let v = Math.ceil(box.x / 50) * 50; v <= box.x + box.w; v += 50) lines.push(v);
    return lines;
  });
  const gridY = $derived.by(() => {
    const lines: number[] = [];
    for (let v = Math.ceil(box.y / 50) * 50; v <= box.y + box.h; v += 50) lines.push(v);
    return lines;
  });

  const uid = $props.id();
  const hatch = `bed-map-hatch-${uid}`;
</script>

{#if drawn.length}
  <figure class={['flex flex-col gap-1', className]}>
    <svg
      viewBox="{box.x} {box.y} {box.w} {box.h}"
      class="w-full rounded-input border border-border bg-muted/40"
      role="group"
      aria-label="Objects on the bed, seen from above"
    >
      <defs>
        <pattern id={hatch} width={3 * scale} height={3 * scale} patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <line x1="0" y1="0" x2="0" y2={3 * scale} class="stroke-muted-foreground" stroke-width={0.6 * scale} />
        </pattern>
      </defs>
      {#if outline}
        <polygon points={path(outline)} class="fill-background stroke-border" stroke-width={0.4 * scale} />
      {/if}
      {#each grid as gx (gx)}
        <line x1={gx} y1={box.y} x2={gx} y2={box.y + box.h} class="stroke-border" stroke-width={0.15 * scale} />
      {/each}
      {#each gridY as gy (gy)}
        <line x1={box.x} y1={gy} x2={box.x + box.w} y2={gy} class="stroke-border" stroke-width={0.15 * scale} />
      {/each}

      {#each drawn as o (o.id)}
        {@const [cx, cy] = centre(o.polygon!)}
        {@const lit = highlight === o.id}
        {@const sy = box.y + box.h - (cy - box.y)}
        <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
        <g
          role={onpick && !o.cancelled ? 'button' : 'img'}
          tabindex={onpick && !o.cancelled ? 0 : undefined}
          aria-label="Object {o.id}: {o.label ?? o.name}{o.cancelled ? ', skipped on the printer' : ''}{o.off ? ', taken off the bed' : ''}{o.marked ? ', ticked' : ''}"
          class={['outline-none', onpick && !o.cancelled && 'cursor-pointer']}
          onpointerenter={() => onhover?.(o.id)}
          onpointerleave={() => onhover?.(undefined)}
          onfocus={() => onhover?.(o.id)}
          onblur={() => onhover?.(undefined)}
          onclick={() => !o.cancelled && onpick?.(o.id)}
          onkeydown={(e) => {
            if ((e.key === 'Enter' || e.key === ' ') && !o.cancelled && onpick) {
              e.preventDefault();
              onpick(o.id);
            }
          }}
        >
          <title>{o.id} · {o.label ?? o.name}{o.cancelled ? ' (skipped on the printer)' : ''}</title>
          <polygon
            points={path(o.polygon!)}
            fill={o.cancelled ? `url(#${hatch})` : o.marked ? 'currentColor' : (o.colour ?? 'currentColor')}
            fill-opacity={o.cancelled ? 1 : lit ? 0.85 : o.off ? 0.2 : 0.55}
            class={[
              o.marked && !o.cancelled ? 'text-destructive' : o.colour || o.cancelled ? '' : 'text-primary',
              lit ? 'stroke-primary' : 'stroke-foreground/60',
            ]}
            stroke-width={(lit ? 1.2 : 0.4) * scale}
            stroke-dasharray={o.off && !o.cancelled ? `${1.5 * scale} ${1 * scale}` : undefined}
          />
          {#if o.cancelled}
            {@const r = 4.5 * scale}
            <line x1={cx - r} y1={sy - r} x2={cx + r} y2={sy + r} class="stroke-destructive" stroke-width={1.2 * scale} />
            <line x1={cx - r} y1={sy + r} x2={cx + r} y2={sy - r} class="stroke-destructive" stroke-width={0.9 * scale} />
          {:else}
            <circle cx={cx} cy={sy} r={4.2 * scale} class={lit ? 'fill-primary' : 'fill-background'} stroke-width={0.3 * scale} />
            <text
              x={cx}
              y={sy}
              text-anchor="middle"
              dominant-baseline="central"
              font-size={4.6 * scale}
              class={['font-medium', lit ? 'fill-primary-foreground' : 'fill-foreground']}>{o.id}</text
            >
          {/if}
        </g>
      {/each}
    </svg>
    <figcaption class="flex flex-wrap gap-x-3 gap-y-0.5 text-xs text-muted-foreground">
      <span>Numbers are the object numbers on the printer.</span>
      {#if objects.some((o) => o.cancelled)}<span class="text-destructive-text">✕ skipped on the printer</span>{/if}
      {#if objects.length > drawn.length}
        <span>{objects.length - drawn.length} object{objects.length - drawn.length === 1 ? '' : 's'} without an outline in the G-code</span>
      {/if}
    </figcaption>
  </figure>
{/if}
