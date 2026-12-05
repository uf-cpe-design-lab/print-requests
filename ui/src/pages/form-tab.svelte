<!--
  The form requesters fill in on the portal, set up by staff: its title, intro
  and terms, the questions asked once per request and the questions asked for
  every part. The print settings are built-in questions: they can be renamed,
  given other choices or left out, and the slicer reads their values.
-->
<script lang="ts">
  import {
    Alert,
    AlertDescription,
    Badge,
    Button,
    Card,
    CardContent,
    CardDescription,
    CardHeader,
    CardTitle,
    ConfirmDialog,
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
    Input,
    Label,
    ListingSkeleton,
    Switch,
    Textarea,
    toast,
  } from '@prusa/connect-ui/primitives';
  import ArrowDownIcon from '@lucide/svelte/icons/arrow-down';
  import ArrowUpIcon from '@lucide/svelte/icons/arrow-up';
  import ExternalIcon from '@lucide/svelte/icons/external-link';
  import PencilIcon from '@lucide/svelte/icons/pencil';
  import PlusIcon from '@lucide/svelte/icons/plus';
  import TrashIcon from '@lucide/svelte/icons/trash-2';
  import { onMount } from 'svelte';

  import ChoiceSelect from '../components/choice-select.svelte';
  import TextInput from '../components/text-input.svelte';
  import { problemOf } from '../lib/api';
  import { heldApi } from '../lib/host';
  import { SUPPORTS_LABEL, type FieldType, type FormAnswer, type FormField, type FormSpec } from '../lib/types';

  const api = heldApi();

  const TYPE_LABEL: Record<FieldType, string> = {
    text: 'Short text',
    textarea: 'Long text',
    number: 'Number',
    select: 'Dropdown',
    multiselect: 'Multiple choice',
    checkbox: 'Yes / no box',
    date: 'Date',
    email: 'E-mail address',
    url: 'Link',
    material: 'Materials',
  };

  const BUILTIN_NOTE: Record<string, string> = {
    title: 'Names the request on the board and in e-mails.',
    needed_by: 'Sorts the board; a past date is refused.',
    notes: 'Shown to staff with the request.',
    material: 'The first choice and backups, from the materials in stock.',
    layer_height: 'Each choice’s value is the layer height in mm the slicer uses.',
    infill: 'Each choice’s value is the infill percentage the slicer uses.',
    supports: 'Each choice tells the slicer what to do.',
    copies: 'How many of each part to print, 1 to 50.',
    description: 'Shown on the part to staff.',
  };

  let answer = $state<FormAnswer | undefined>(undefined);
  let spec = $state<FormSpec | undefined>(undefined);
  let savedJson = $state('');
  let problem = $state('');
  let busy = $state(false);
  let editing = $state<string | undefined>(undefined);
  let portal = $state('');
  let exporting = $state(false);
  let importText = $state('');
  let importProblem = $state('');
  let resetting = $state(false);

  const dirty = $derived(!!spec && JSON.stringify(spec) !== savedJson);
  const requestFields = $derived(spec?.fields.filter((f) => f.scope === 'request') ?? []);
  const partFields = $derived(spec?.fields.filter((f) => f.scope === 'part') ?? []);

  const keep = (next: FormSpec) => {
    spec = structuredClone(next);
    savedJson = JSON.stringify(next);
  };

  onMount(async () => {
    try {
      const [form, status] = await Promise.all([api.form(), api.status()]);
      answer = form;
      keep(form.form);
      portal = status.portal_url || (status.portal_port ? `http://${location.hostname}:${status.portal_port}` : '');
    } catch (error) {
      problem = problemOf(error);
    }
  });

  const save = async () => {
    if (!spec) return;
    busy = true;
    problem = '';
    try {
      keep((await api.setForm(spec)).form);
      toast.success('The form is saved. The portal shows it now.');
    } catch (error) {
      problem = problemOf(error);
    } finally {
      busy = false;
    }
  };

  const slug = (text: string) =>
    text
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '_')
      .replace(/^[^a-z]+|_+$/g, '')
      .slice(0, 40) || 'question';

  const uniqueKey = (base: string) => {
    let key = base;
    for (let n = 2; spec!.fields.some((f) => f.id === key); n++) key = `${base}_${n}`;
    return key;
  };

  const add = (scope: 'request' | 'part') => {
    const field: FormField = { id: uniqueKey(scope === 'part' ? 'part_question' : 'question'), type: 'text', scope, label: 'New question' };
    // A new part question goes before the description; a request question at the end.
    spec!.fields.push(field);
    editing = field.id;
  };

  const move = (field: FormField, step: -1 | 1) => {
    const list = spec!.fields;
    const same = list.filter((f) => f.scope === field.scope);
    const at = same.indexOf(field);
    const other = same[at + step];
    if (!other) return;
    const i = list.indexOf(field);
    const j = list.indexOf(other);
    [list[i], list[j]] = [list[j]!, list[i]!];
  };

  const remove = (field: FormField) => {
    spec!.fields = spec!.fields.filter((f) => f !== field);
    if (editing === field.id) editing = undefined;
  };

  const setType = (field: FormField, type: FieldType) => {
    field.type = type;
    if ((type === 'select' || type === 'multiselect') && !field.options?.length) {
      field.options = [
        { value: 'option_1', label: 'Option 1' },
        { value: 'option_2', label: 'Option 2' },
      ];
    }
    if (type !== 'number') {
      delete field.min;
      delete field.max;
      delete field.step;
    }
    field.default = '';
  };

  const num = (text: string): number | undefined => (text.trim() === '' || Number.isNaN(Number(text)) ? undefined : Number(text));

  const openImport = () => {
    importText = JSON.stringify(spec, null, 2);
    importProblem = '';
    exporting = true;
  };

  const applyImport = () => {
    try {
      const parsed = JSON.parse(importText) as FormSpec;
      if (!parsed || typeof parsed.title !== 'string' || !Array.isArray(parsed.fields)) throw new Error('It needs a title and a list of fields.');
      spec = parsed;
      exporting = false;
      toast('Imported. Save to use it.');
    } catch (error) {
      importProblem = error instanceof Error ? error.message : String(error);
    }
  };

  const copyJson = async () => {
    try {
      await navigator.clipboard.writeText(importText);
      toast.success('Copied');
    } catch {
      importProblem = 'The browser did not allow copying. Select the text and copy it.';
    }
  };

  const optionValueHint = (field: FormField) =>
    field.id === 'layer_height' ? 'mm, such as 0.15' : field.id === 'infill' ? 'percent, such as 15' : 'kept value';
</script>

{#snippet fieldEditor(field: FormField)}
  <div class="grid gap-4 border-t border-border bg-muted/40 p-4 @2xl:grid-cols-2">
    <div class="flex flex-col gap-1.5">
      <Label for="label-{field.id}">Label</Label>
      <TextInput id="label-{field.id}" bind:value={field.label} />
    </div>
    {#if !field.builtin}
      <div class="flex flex-col gap-1.5">
        <Label for="key-{field.id}">Key</Label>
        <TextInput id="key-{field.id}" bind:value={field.id} oninput={() => (editing = field.id)} />
        <span class="text-xs text-muted-foreground">Lower-case letters, digits and _. It names the answer in exports.</span>
      </div>
      <div class="flex flex-col gap-1.5">
        <Label>Type</Label>
        <ChoiceSelect
          label="Question type"
          value={field.type}
          items={(answer?.types ?? []).map((t) => ({ value: t, label: TYPE_LABEL[t] }))}
          onchange={(t) => setType(field, t as FieldType)}
        />
      </div>
      <div class="flex flex-col gap-1.5">
        <Label>Asked</Label>
        <ChoiceSelect
          label="When the question is asked"
          value={field.scope}
          items={[
            { value: 'request', label: 'Once per request' },
            { value: 'part', label: 'For every part' },
          ]}
          onchange={(s) => (field.scope = s as 'request' | 'part')}
        />
      </div>
    {/if}
    <div class="flex flex-col gap-1.5 @2xl:col-span-2">
      <Label for="help-{field.id}">Help text</Label>
      <TextInput id="help-{field.id}" bind:value={field.help} placeholder="Shown under the question" />
    </div>
    {#if ['text', 'textarea', 'number', 'email', 'url'].includes(field.type)}
      <div class="flex flex-col gap-1.5">
        <Label for="ph-{field.id}">Placeholder</Label>
        <TextInput id="ph-{field.id}" bind:value={field.placeholder} placeholder="An example answer" />
      </div>
    {/if}
    {#if field.type === 'text' || field.type === 'textarea'}
      <div class="flex flex-col gap-1.5">
        <Label for="len-{field.id}">Longest answer</Label>
        <Input
          id="len-{field.id}"
          type="number"
          min="0"
          value={field.max_length ?? ''}
          oninput={(e) => (field.max_length = num(e.currentTarget.value))}
          placeholder={field.type === 'textarea' ? '4000' : '300'}
        />
      </div>
      <div class="flex flex-col gap-1.5">
        <Label for="pat-{field.id}">Pattern</Label>
        <TextInput id="pat-{field.id}" bind:value={field.pattern} placeholder={'[A-Z]{3}\\d{4}[A-Z]?'} class="font-mono" />
        <span class="text-xs text-muted-foreground">A regular expression the whole answer must match. Leave empty for any.</span>
      </div>
      <div class="flex flex-col gap-1.5">
        <Label for="hint-{field.id}">Said when it does not match</Label>
        <TextInput id="hint-{field.id}" bind:value={field.pattern_hint} placeholder="Like ABC1234" />
      </div>
    {/if}
    {#if field.type === 'number'}
      {#each [['min', 'Smallest'], ['max', 'Largest'], ['step', 'Step']] as [key, text] (key)}
        <div class="flex flex-col gap-1.5">
          <Label for="{key}-{field.id}">{text}</Label>
          <Input
            id="{key}-{field.id}"
            type="number"
            value={field[key as 'min' | 'max' | 'step'] ?? ''}
            disabled={field.id === 'copies' && key === 'step'}
            oninput={(e) => (field[key as 'min' | 'max' | 'step'] = num(e.currentTarget.value))}
          />
        </div>
      {/each}
      <div class="flex flex-col gap-1.5">
        <Label for="def-{field.id}">Starts at</Label>
        <TextInput id="def-{field.id}" type="number" bind:value={field.default} />
      </div>
    {/if}
    {#if field.type === 'date'}
      <div class="flex flex-col gap-1.5">
        <Label for="def-{field.id}">Starts at</Label>
        <TextInput id="def-{field.id}" type="date" bind:value={field.default} />
      </div>
    {/if}
    {#if field.type === 'checkbox'}
      <Label class="flex items-center gap-2">
        <Switch checked={field.default === 'true'} onCheckedChange={(on: boolean) => (field.default = on ? 'true' : '')} />
        Ticked at first
      </Label>
    {/if}
    {#if field.type === 'material'}
      <div class="flex flex-col gap-1.5">
        <Label>Backups</Label>
        <ChoiceSelect
          label="How many backup materials"
          value={String(field.backups ?? 0)}
          items={[0, 1, 2, 3].map((n) => ({ value: String(n), label: n === 0 ? 'None, one material only' : `Up to ${n}` }))}
          onchange={(n) => (field.backups = Number(n))}
        />
      </div>
      <div class="flex flex-col gap-1.5">
        <Label for="any-{field.id}">The choice that leaves it to staff</Label>
        <TextInput id="any-{field.id}" bind:value={field.any} placeholder="No preference" />
        <span class="text-xs text-muted-foreground">Leave empty to make every requester choose a material.</span>
      </div>
    {/if}
    {#if field.type === 'select' || field.type === 'multiselect'}
      <div class="flex flex-col gap-2 @2xl:col-span-2">
        <Label>Choices</Label>
        {#each field.options ?? [] as option, i (i)}
          <div class="flex flex-wrap items-center gap-2">
            <TextInput class="min-w-40 flex-1" bind:value={option.label} aria-label="Choice {i + 1} label" placeholder="What people see" />
            {#if field.id === 'supports'}
              <ChoiceSelect
                class="w-56"
                label="What the slicer does for choice {i + 1}"
                value={option.value}
                items={(answer?.supports ?? []).map((s) => ({ value: s, label: SUPPORTS_LABEL[s] ?? s }))}
                onchange={(v) => (option.value = v)}
              />
            {:else}
              <TextInput class="w-40 font-mono" bind:value={option.value} aria-label="Choice {i + 1} value" placeholder={optionValueHint(field)} />
            {/if}
            {#if field.type === 'select'}
              <Button
                variant={field.default === option.value ? 'secondary' : 'ghost'}
                size="sm"
                onclick={() => (field.default = field.default === option.value ? '' : option.value)}
              >
                {field.default === option.value ? 'Starts here' : 'Start here'}
              </Button>
            {/if}
            <Button variant="ghost" size="icon-sm" label="Remove choice {i + 1}" disabled={(field.options?.length ?? 0) <= 1} onclick={() => field.options!.splice(i, 1)}>
              <TrashIcon aria-hidden="true" />
            </Button>
          </div>
        {/each}
        <div>
          <Button
            variant="ghost"
            size="sm"
            onclick={() => (field.options = [...(field.options ?? []), { value: field.id === 'supports' ? 'none' : '', label: '' }])}
          >
            <PlusIcon aria-hidden="true" /> Add a choice
          </Button>
        </div>
      </div>
    {/if}
    <div class="flex flex-wrap items-center gap-6 @2xl:col-span-2">
      {#if field.id !== 'copies'}
        <Label class="flex items-center gap-2"><Switch checked={!!field.required} onCheckedChange={(on: boolean) => (field.required = on)} /> Required</Label>
      {/if}
      {#if field.scope === 'request'}
        <Label class="flex items-center gap-2"><Switch checked={!!field.board} onCheckedChange={(on: boolean) => (field.board = on)} /> Show on the board</Label>
      {/if}
      <Button class="ms-auto" variant="secondary" size="sm" onclick={() => (editing = undefined)}>Done</Button>
    </div>
  </div>
{/snippet}

{#snippet questionList(title: string, description: string, fields: FormField[], scope: 'request' | 'part')}
  <Card density="flush">
    <CardHeader class="p-4">
      <CardTitle>{title}</CardTitle>
      <CardDescription>{description}</CardDescription>
    </CardHeader>
    <CardContent>
      <ul class="flex flex-col divide-y divide-border border-t border-border">
        {#each fields as field, i (field)}
          <li class={field.off ? 'opacity-60' : ''}>
            <div class="flex flex-wrap items-center gap-2 px-4 py-2.5">
              <div class="flex min-w-0 flex-1 flex-col">
                <span class="flex flex-wrap items-center gap-2">
                  <span class="font-medium">{field.label}</span>
                  {#if field.required}<span class="text-destructive-text" aria-label="required">*</span>{/if}
                  <Badge variant="outline" size="sm">{TYPE_LABEL[field.type]}</Badge>
                  {#if field.builtin}<Badge variant="secondary" size="sm">built in</Badge>{/if}
                  {#if field.board}<Badge variant="info" size="sm">on the board</Badge>{/if}
                </span>
                <span class="truncate text-xs text-muted-foreground">
                  {field.builtin ? BUILTIN_NOTE[field.id] : field.help || field.id}
                  {#if field.options?.length} · {field.options.map((o) => o.label).join(', ')}{/if}
                </span>
              </div>
              {#if field.builtin}
                <Label class="flex items-center gap-2 text-xs text-muted-foreground">
                  <Switch size="sm" checked={!field.off} onCheckedChange={(on: boolean) => (field.off = !on)} />
                  {field.off ? 'Left out' : 'Asked'}
                </Label>
              {/if}
              <Button variant="ghost" size="icon-sm" label="Move {field.label} up" disabled={i === 0} onclick={() => move(field, -1)}>
                <ArrowUpIcon aria-hidden="true" />
              </Button>
              <Button variant="ghost" size="icon-sm" label="Move {field.label} down" disabled={i === fields.length - 1} onclick={() => move(field, 1)}>
                <ArrowDownIcon aria-hidden="true" />
              </Button>
              <Button variant="ghost" size="icon-sm" label="Edit {field.label}" onclick={() => (editing = editing === field.id ? undefined : field.id)}>
                <PencilIcon aria-hidden="true" />
              </Button>
              {#if !field.builtin}
                <Button variant="ghost" size="icon-sm" label="Remove {field.label}" onclick={() => remove(field)}>
                  <TrashIcon aria-hidden="true" />
                </Button>
              {/if}
            </div>
            {#if editing === field.id}
              {@render fieldEditor(field)}
            {/if}
          </li>
        {/each}
      </ul>
      <div class="border-t border-border p-3">
        <Button variant="ghost" size="sm" onclick={() => add(scope)}>
          <PlusIcon aria-hidden="true" /> Add a question
        </Button>
      </div>
    </CardContent>
  </Card>
{/snippet}

<div class="flex flex-col gap-4">
  {#if problem}
    <Alert variant="destructive"><AlertDescription>{problem}</AlertDescription></Alert>
  {/if}

  {#if !spec}
    {#if !problem}<ListingSkeleton label="Reading the form" rows={6} />{/if}
  {:else}
    <div class="sticky top-0 z-10 flex flex-wrap items-center gap-2 rounded-card border border-border bg-card p-3">
      <span class="text-sm {dirty ? 'font-medium' : 'text-muted-foreground'}">
        {dirty ? 'Unsaved changes' : 'The portal shows this form.'}
      </span>
      {#if answer && !answer.estimates}
        <Badge variant="warning" size="sm" title={answer.estimates_note}>Estimates off</Badge>
      {/if}
      <div class="ms-auto flex flex-wrap gap-2">
        {#if portal}
          <Button variant="ghost" size="sm" onclick={() => window.open(portal, '_blank', 'noopener')}>
            <ExternalIcon aria-hidden="true" /> Open the portal
          </Button>
        {/if}
        <Button variant="ghost" size="sm" onclick={openImport}>Export / import</Button>
        <Button variant="ghost" size="sm" onclick={() => (resetting = true)}>Start over</Button>
        <Button variant="secondary" size="sm" disabled={!dirty || busy} onclick={() => keep(JSON.parse(savedJson))}>Discard</Button>
        <Button size="sm" disabled={!dirty || busy} pending={busy} onclick={save}>Save</Button>
      </div>
    </div>

    <Card>
      <CardHeader>
        <CardTitle>Page</CardTitle>
        <CardDescription>What the top of the form says, and the terms a requester accepts.</CardDescription>
      </CardHeader>
      <CardContent class="grid gap-4 @2xl:grid-cols-2">
        <div class="flex flex-col gap-1.5 @2xl:col-span-2">
          <Label for="form-title">Title</Label>
          <TextInput id="form-title" bind:value={spec.title} />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="form-intro">Introduction</Label>
          <Textarea id="form-intro" bind:value={spec.intro} rows={4} />
        </div>
        <div class="flex flex-col gap-1.5">
          <Label for="form-terms">Terms</Label>
          <Textarea id="form-terms" bind:value={spec.terms} rows={4} placeholder="Leave empty to ask for no agreement" />
        </div>
      </CardContent>
    </Card>

    <p class="text-sm text-muted-foreground">
      Every form also asks for the requester’s name and e-mail address and takes the model files.
    </p>

    {@render questionList('Asked once per request', 'About the whole request, such as the team or project.', requestFields, 'request')}
    {@render questionList(
      'Asked for every part',
      'Answered once for all parts, and each part may change its own. The print settings are here.',
      partFields,
      'part',
    )}
  {/if}
</div>

<Dialog bind:open={exporting}>
  <DialogContent class="max-w-2xl">
    <DialogHeader>
      <DialogTitle>Export or import the form</DialogTitle>
      <DialogDescription>Copy this to keep it or to move it to another server. Paste a form here and import it to replace this one.</DialogDescription>
    </DialogHeader>
    <Textarea bind:value={importText} rows={16} resizable class="max-h-[60vh] font-mono text-xs" aria-label="The form as JSON" />
    {#if importProblem}<p class="text-sm text-destructive-text">{importProblem}</p>{/if}
    <DialogFooter>
      <Button variant="ghost" onclick={copyJson}>Copy</Button>
      <Button onclick={applyImport}>Import</Button>
    </DialogFooter>
  </DialogContent>
</Dialog>

<ConfirmDialog
  bind:open={resetting}
  title="Start over with the default form?"
  description="Your questions are replaced by the default ones. Nothing changes on the portal until you save."
  confirmLabel="Start over"
  onConfirm={() => {
    // answer is reactive state, a proxy structuredClone cannot copy.
    if (answer) spec = $state.snapshot(answer.default);
    resetting = false;
  }}
/>
