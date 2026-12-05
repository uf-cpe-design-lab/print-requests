<script lang="ts">
  import type { Snippet } from 'svelte';

  let {
    serviceName,
    contact,
    current,
    children,
  }: { serviceName: string; contact: string; current: string; children: Snippet } = $props();

  const link = (active: boolean) => [
    'rounded-button px-2.5 py-1.5 text-sm font-medium outline-none focus-visible:ring-2 focus-visible:ring-ring',
    active ? 'bg-accent text-foreground' : 'text-muted-foreground hover:bg-accent hover:text-foreground',
  ];
</script>

<div class="flex min-h-dvh flex-col">
  <header class="border-b border-border bg-card">
    <div class="mx-auto flex h-14 max-w-4xl items-center justify-between gap-3 px-4">
      <a href="/" class="min-w-0 truncate text-base font-semibold tracking-tight">{serviceName || 'Print requests'}</a>
      <nav class="flex shrink-0 items-center gap-1" aria-label="Portal">
        <a href="/" class={link(current === 'form')} aria-current={current === 'form' ? 'page' : undefined}>New request</a>
        <a href="/my" class={link(current === 'my')} aria-current={current === 'my' ? 'page' : undefined}>My requests</a>
      </nav>
    </div>
  </header>

  <main class="mx-auto w-full max-w-4xl flex-1 px-4 py-6 @container sm:py-8">
    {@render children()}
  </main>

  <footer class="border-t border-border">
    <div class="mx-auto flex max-w-4xl flex-col gap-1 px-4 py-4 text-xs text-muted-foreground sm:flex-row sm:justify-between">
      <span>{contact}</span>
      <span>Built on Prusa Connect by Prusa Research</span>
    </div>
  </footer>
</div>
