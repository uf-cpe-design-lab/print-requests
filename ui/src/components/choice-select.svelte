<!--
  The library's Select with its parts put together: a trigger that shows the
  chosen label and a list of the items.
-->
<script lang="ts">
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@prusa/connect-ui/primitives';
  import type { ClassValue } from 'svelte/elements';

  let {
    value,
    items,
    label,
    placeholder = 'Choose…',
    size = 'md',
    disabled = false,
    class: className = undefined,
    onchange,
  }: {
    value: string;
    items: { value: string; label: string; disabled?: boolean }[];
    label: string;
    placeholder?: string;
    size?: 'sm' | 'md' | 'lg';
    disabled?: boolean;
    class?: ClassValue | undefined;
    onchange: (value: string) => void;
  } = $props();
</script>

<Select {value} {items} {disabled} onValueChange={(next: string) => onchange(next)}>
  <SelectTrigger aria-label={label} {size} class={['w-full min-w-0', className]}>
    <SelectValue {placeholder} />
  </SelectTrigger>
  <SelectContent>
    {#each items as item (item.value)}
      <SelectItem value={item.value} label={item.label} disabled={item.disabled}>{item.label}</SelectItem>
    {/each}
  </SelectContent>
</Select>
