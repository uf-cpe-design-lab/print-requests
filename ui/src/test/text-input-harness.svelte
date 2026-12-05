<!-- A TextInput bound to state, which it draws back as JSON. -->
<script lang="ts">
  import TextInput from '../components/text-input.svelte';

  let {
    initial = undefined,
    asNumber = false,
    oninput = undefined,
  }: { initial?: string | number | undefined; asNumber?: boolean; oninput?: ((event: Event) => void) | undefined } = $props();

  // svelte-ignore state_referenced_locally
  let value = $state<string | number | undefined>(initial);
</script>

<TextInput aria-label="Amount" placeholder="Type here" {asNumber} {oninput} bind:value />
<output data-testid="value">{value === undefined ? 'undefined' : JSON.stringify(value)}</output>
