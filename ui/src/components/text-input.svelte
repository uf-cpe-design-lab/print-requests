<!--
  The library's Input with a value that binds. asNumber keeps a number, and
  undefined for an empty box.
-->
<script lang="ts">
  import { Input, type InputProps } from '@prusa/connect-ui/primitives';

  let {
    value = $bindable(),
    asNumber = false,
    size = 'md',
    oninput = undefined,
    ...rest
  }: Omit<InputProps, 'value'> & {
    value?: string | number | undefined;
    asNumber?: boolean;
  } = $props();
</script>

<Input
  {...rest}
  {size}
  value={value ?? ''}
  oninput={(event: Event & { currentTarget: HTMLInputElement }) => {
    const text = event.currentTarget.value;
    value = asNumber ? (text === '' ? undefined : Number(text)) : text;
    (oninput as ((event: Event & { currentTarget: HTMLInputElement }) => void) | undefined)?.(event);
  }}
/>
