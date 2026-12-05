<!--
  One question of the form, drawn by its type with the library's controls.
-->
<script lang="ts">
  import { Checkbox, Field, Input, Label, Textarea } from '@prusa/connect-ui/primitives';

  import { today } from '../lib/format';
  import type { FormField, Material, Value } from '../lib/types';
  import MaterialPicker from './MaterialPicker.svelte';
  import SelectControl from './SelectControl.svelte';

  let {
    field,
    value,
    error,
    materials = [],
    anyName = '',
    idPrefix = '',
    onchange,
  }: {
    field: FormField;
    value: Value | undefined;
    error?: string | undefined;
    materials?: Material[];
    anyName?: string;
    idPrefix?: string;
    onchange: (value: Value) => void;
  } = $props();

  const uid = $props.id();
  const id = $derived(`${idPrefix}${field.id}-${uid}`);
  const label = $derived(field.required ? `${field.label} *` : field.label);
  const text = $derived(value === undefined || value === null ? '' : String(value));
  const list = $derived(Array.isArray(value) ? value : []);

  const inputType = $derived(
    field.type === 'number' ? 'number' : field.type === 'date' ? 'date' : field.type === 'email' ? 'email' : field.type === 'url' ? 'url' : 'text',
  );

  function toggle(option: string, on: boolean) {
    onchange(on ? [...list, option] : list.filter((v) => v !== option));
  }
</script>

{#if field.type === 'textarea'}
  <Field
    {label}
    description={field.help}
    {error}
    control={Textarea}
    controlProps={{
      id,
      value: text,
      placeholder: field.placeholder,
      rows: 3,
      maxlength: field.max_length || undefined,
      oninput: (e: Event) => onchange((e.currentTarget as HTMLTextAreaElement).value),
    }}
  />
{:else if field.type === 'select'}
  <Field
    {label}
    description={field.help}
    {error}
    control={SelectControl}
    controlProps={{
      id,
      value: text,
      options: field.options ?? [],
      placeholder: field.placeholder || 'Choose…',
      onValueChange: (v: string) => onchange(v),
    }}
  />
{:else if field.type === 'checkbox'}
  <div class="flex flex-col gap-1">
    <div class="flex items-start gap-2">
      <Checkbox
        {id}
        checked={value === true}
        onCheckedChange={(on) => onchange(on === true)}
        aria-invalid={error ? true : undefined}
        class="mt-0.5"
      />
      <Label for={id} class="leading-snug font-normal">{label}</Label>
    </div>
    {#if field.help}<p class="pl-6 text-sm text-muted-foreground">{field.help}</p>{/if}
    {#if error}<p role="alert" class="pl-6 text-sm text-destructive-text">{error}</p>{/if}
  </div>
{:else if field.type === 'multiselect'}
  <fieldset class="flex flex-col gap-2">
    <legend class="mb-2 text-sm leading-none font-medium">{label}</legend>
    <div class="flex flex-col gap-1.5">
      {#each field.options ?? [] as option (option.value)}
        <div class="flex items-center gap-2">
          <Checkbox
            id="{id}-{option.value}"
            checked={list.includes(option.value)}
            onCheckedChange={(on) => toggle(option.value, on === true)}
          />
          <Label for="{id}-{option.value}" class="font-normal">{option.label}</Label>
        </div>
      {/each}
    </div>
    {#if field.help}<p class="text-sm text-muted-foreground">{field.help}</p>{/if}
    {#if error}<p role="alert" class="text-sm text-destructive-text">{error}</p>{/if}
  </fieldset>
{:else if field.type === 'material'}
  <fieldset class="flex flex-col gap-2">
    <legend class="mb-1 text-sm leading-none font-medium">{label}</legend>
    {#if field.help}<p class="text-sm text-muted-foreground">{field.help}</p>{/if}
    <MaterialPicker
      {id}
      {materials}
      {anyName}
      value={list}
      limit={(field.backups ?? 0) + 1}
      onchange={(v) => onchange(v)}
    />
    {#if error}<p role="alert" class="text-sm text-destructive-text">{error}</p>{/if}
  </fieldset>
{:else}
  <Field
    {label}
    description={field.help}
    {error}
    control={Input}
    controlProps={{
      id,
      type: inputType,
      value: text,
      placeholder: field.placeholder,
      min: field.type === 'date' && field.id === 'needed_by' ? today() : field.min,
      max: field.max,
      step: field.step,
      maxlength: field.type === 'number' || field.type === 'date' ? undefined : field.max_length || undefined,
      inputmode: field.type === 'number' ? 'decimal' : undefined,
      oninput: (e: Event) => onchange((e.currentTarget as HTMLInputElement).value),
    }}
  />
{/if}
