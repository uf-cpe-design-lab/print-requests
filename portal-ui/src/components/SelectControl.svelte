<!--
  A select a Field can wrap: Field hands its control an id, a describedby and
  the invalid flag, and a Select is several parts, so this puts them on the
  trigger, which is what takes focus.
-->
<script lang="ts">
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@prusa/connect-ui/primitives';
  import type { ClassValue } from 'svelte/elements';

  import type { Option } from '../lib/types';

  let {
    id,
    value,
    options,
    placeholder = 'Choose…',
    onValueChange,
    class: className,
    'aria-describedby': describedBy,
    'aria-invalid': invalid,
  }: {
    id?: string | null;
    value: string;
    options: Option[];
    placeholder?: string;
    onValueChange: (value: string) => void;
    class?: ClassValue;
    'aria-describedby'?: string | null;
    'aria-invalid'?: boolean | 'true' | 'false' | 'grammar' | 'spelling' | null;
  } = $props();

  const items = $derived(options.map((o) => ({ value: o.value, label: o.label })));
</script>

<Select {value} {items} {onValueChange}>
  <SelectTrigger
    id={id ?? undefined}
    aria-describedby={describedBy ?? undefined}
    aria-invalid={invalid ?? undefined}
    class={['w-full', className]}
  >
    <SelectValue {placeholder} />
  </SelectTrigger>
  <SelectContent>
    {#each options as option (option.value)}
      <SelectItem value={option.value} label={option.label}>{option.label}</SelectItem>
    {/each}
  </SelectContent>
</Select>
