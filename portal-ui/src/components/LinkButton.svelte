<!-- A link that looks like the library's Button, through its `child` snippet. -->
<script lang="ts">
  import { Button } from '@prusa/connect-ui/primitives';
  import type { Snippet } from 'svelte';

  let {
    href,
    variant = 'default',
    children,
  }: { href: string; variant?: 'default' | 'secondary' | 'ghost' | 'link'; children: Snippet } = $props();
</script>

<Button {variant}>
  {#snippet child({ props })}
    <a {...props} {href}>{@render children()}</a>
  {/snippet}
</Button>
