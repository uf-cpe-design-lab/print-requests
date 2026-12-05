<!-- The material picker as a page holds it: the value in state, fed back. -->
<script lang="ts">
  import MaterialPicker from '../components/material-picker.svelte';
  import type { Choice } from '../lib/types';

  let {
    initial = [],
    choices,
    backups = undefined,
    onchange = () => undefined,
  }: { initial?: string[]; choices: Choice[]; backups?: number | undefined; onchange?: (next: string[]) => void } = $props();

  // svelte-ignore state_referenced_locally
  let value = $state<string[]>([...initial]);
</script>

<MaterialPicker
  {value}
  {choices}
  {backups}
  onchange={(next) => {
    value = next;
    onchange(next);
  }}
/>
<output data-testid="value">{JSON.stringify(value)}</output>
