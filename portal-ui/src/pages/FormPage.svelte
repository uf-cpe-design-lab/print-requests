<!--
  The request form. Everything it asks comes from the form staff set up
  (config.form). Files upload as soon as they are picked, so an estimate can
  slice them and the submission only names them.
-->
<script lang="ts">
  import CalculatorIcon from '@lucide/svelte/icons/calculator';
  import CircleCheckIcon from '@lucide/svelte/icons/circle-check';
  import FileBoxIcon from '@lucide/svelte/icons/file-box';
  import SlidersHorizontalIcon from '@lucide/svelte/icons/sliders-horizontal';
  import XIcon from '@lucide/svelte/icons/x';
  import LinkButton from '../components/LinkButton.svelte';
  import {
    Alert,
    AlertDescription,
    AlertTitle,
    Badge,
    Button,
    Card,
    CardContent,
    CardDescription,
    CardHeader,
    CardTitle,
    Checkbox,
    Field,
    FileDropzone,
    Input,
    Label,
    PageHeader,
    Progress,
    Spinner,
    Switch,
    toast,
  } from '@prusa/connect-ui/primitives';

  import ModelPreview from '../components/ModelPreview.svelte';
  import Question from '../components/Question.svelte';
  import { ApiError, get, send, upload } from '../lib/api';
  import { bytes, duration, grams } from '../lib/format';
  import type { Answers, Config, Draft, FormEstimate, FormField, Submitted, Value } from '../lib/types';
  import { check, initial, same, short } from '../lib/validate';

  let { config }: { config: Config } = $props();

  const spec = $derived(config.form);
  const requestFields = $derived(spec.fields.filter((f) => f.scope === 'request' && !f.off));
  const partFields = $derived(spec.fields.filter((f) => f.scope === 'part' && !f.off));
  const summaryFields = $derived(partFields.filter((f) => f.builtin && f.id !== 'description'));

  function start(field: FormField): Value | undefined {
    // Nothing is chosen at first: the first pill pressed is the first choice.
    if (field.type === 'material') return [];
    return initial(field);
  }

  // svelte-ignore state_referenced_locally
  let answers = $state<Answers>(Object.fromEntries(config.form.fields.filter((f) => f.scope === 'request').map((f) => [f.id, start(f) ?? ''])));
  // svelte-ignore state_referenced_locally
  let all = $state<Answers>(Object.fromEntries(config.form.fields.filter((f) => f.scope === 'part').map((f) => [f.id, start(f) ?? ''])));
  // svelte-ignore state_referenced_locally
  let name = $state('');
  // svelte-ignore state_referenced_locally
  let email = $state(config.email);
  let accepted = $state(false);

  interface Part {
    key: number;
    name: string;
    size: number;
    progress: number;
    draft?: Draft;
    error?: string;
    abort?: () => void;
    custom: boolean;
    own: Answers;
  }

  let parts = $state<Part[]>([]);
  let nextKey = 0;

  let errors = $state<Record<string, string>>({});
  let partErrors = $state<Record<number, Record<string, string>>>({});
  let serverError = $state('');
  let submitting = $state(false);
  let submitted = $state<Submitted | undefined>();

  let estimate = $state<FormEstimate | undefined>();
  let estimating = $state(false);
  let estimateStale = $state(false);
  let estimateError = $state('');

  const uploading = $derived(parts.some((p) => !p.draft && !p.error));
  const ready = $derived(parts.filter((p) => p.draft));
  const domains = $derived((config.allowed_domains ?? []).filter(Boolean));

  function merged(part: Part): Answers {
    return { ...all, ...part.own };
  }

  function setAnswer(id: string, value: Value) {
    answers[id] = value;
    if (errors[id]) delete errors[id];
  }

  function setAll(id: string, value: Value) {
    all[id] = value;
    if (errors[`all.${id}`]) delete errors[`all.${id}`];
    staleEstimate();
  }

  function setOwn(part: Part, id: string, value: Value) {
    if (same(value, all[id])) delete part.own[id];
    else part.own[id] = value;
    if (partErrors[part.key]?.[id]) delete partErrors[part.key]![id];
    staleEstimate();
  }

  function staleEstimate() {
    if (estimate) estimateStale = true;
  }

  function addFiles(files: File[]) {
    const room = config.max_files - parts.length;
    if (room <= 0) {
      toast.error(`A request carries at most ${config.max_files} files.`);
      return;
    }
    if (files.length > room) toast.warning(`Only the first ${room} file(s) were added; a request carries at most ${config.max_files}.`);

    for (const file of files.slice(0, room)) {
      if (file.size > config.max_upload_mib * 1024 * 1024) {
        toast.error(`${file.name} is larger than ${config.max_upload_mib} MiB.`);
        continue;
      }
      const part: Part = { key: nextKey++, name: file.name, size: file.size, progress: 0, custom: false, own: {} };
      parts.push(part);
      const live = parts[parts.length - 1]!;
      const job = upload<Draft>(file, (fraction) => (live.progress = fraction));
      live.abort = job.abort;
      job.done
        .then((draft) => {
          live.draft = draft;
          live.progress = 1;
        })
        .catch((err: ApiError) => {
          if (err.status !== -1) live.error = err.message;
        });
    }
    staleEstimate();
  }

  function removePart(part: Part) {
    part.abort?.();
    if (part.draft) void send('DELETE', `/api/drafts/${encodeURIComponent(part.draft.id)}`).catch(() => {});
    parts = parts.filter((p) => p.key !== part.key);
    delete partErrors[part.key];
    staleEstimate();
  }

  function payloadParts() {
    return ready.map((p) => ({ draft: p.draft!.id, own: p.custom ? cleanOwn(p.own) : {} }));
  }

  function cleanOwn(own: Answers): Answers {
    return Object.fromEntries(Object.entries(own).filter(([id]) => partFields.some((f) => f.id === id)));
  }

  // The server builds 3D previews of the meshes it reads.
  const previewable = (name: string) => /\.(stl|obj|3mf)$/i.test(name);

  // The colour of the part's first material, to tint its preview.
  function colourOf(part: Part): string | undefined {
    const chosen = merged(part)['material'];
    const first = Array.isArray(chosen) ? chosen[0] : undefined;
    return first === undefined ? undefined : config.materials.find((m) => m.name === first)?.color;
  }

  function summary(part: Part): string {
    const values = merged(part);
    return summaryFields
      .map((f) => short(f, values[f.id], (name) => config.materials.find((m) => m.name === name)?.label || name))
      .filter(Boolean)
      .join(' · ');
  }

  async function calculate() {
    estimateError = '';
    estimating = true;
    estimateStale = false;
    try {
      const { id } = await send<{ id: string }>('POST', '/api/estimates', { all, parts: payloadParts() });
      for (;;) {
        const view = await get<FormEstimate>(`/api/estimates/${encodeURIComponent(id)}`);
        estimate = view;
        if (view.done) break;
        await new Promise((r) => setTimeout(r, 1500));
      }
    } catch (err) {
      estimateError = (err as Error).message;
    } finally {
      estimating = false;
    }
  }

  function validate(): boolean {
    const found: Record<string, string> = {};
    if (!name.trim()) found.name = 'Your name is missing.';
    if (!email.trim()) found.email = 'Your e-mail address is missing.';
    else if (!/^[^\s@]+@[^\s@]+$/.test(email.trim())) found.email = 'This is an e-mail address.';
    else if (domains.length && !domains.some((d) => email.trim().toLowerCase().endsWith('@' + d) || email.trim().toLowerCase().endsWith('.' + d)))
      found.email = `Use your ${domains.map((d) => '@' + d).join(' or ')} address.`;

    for (const field of requestFields) {
      const said = check(field, answers[field.id]);
      if (said) found[field.id] = said;
    }
    for (const field of partFields) {
      const said = check(field, all[field.id]);
      if (said) found[`all.${field.id}`] = said;
    }
    const perPart: Record<number, Record<string, string>> = {};
    for (const part of parts) {
      if (!part.custom) continue;
      const values = merged(part);
      for (const field of partFields) {
        const said = check(field, values[field.id]);
        if (said) (perPart[part.key] ??= {})[field.id] = said;
      }
    }
    if (parts.length === 0) found.files = 'Add at least one model file.';
    else if (parts.some((p) => p.error)) found.files = 'Remove the files that did not upload.';
    if (spec.terms && !accepted) found.terms = 'Accept the terms to send the request.';

    errors = found;
    partErrors = perPart;
    return Object.keys(found).length === 0 && Object.keys(perPart).length === 0;
  }

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    serverError = '';
    if (!validate()) {
      requestAnimationFrame(() => document.querySelector('[aria-invalid="true"], [role="alert"]')?.scrollIntoView({ block: 'center', behavior: 'smooth' }));
      return;
    }
    submitting = true;
    try {
      submitted = await send<Submitted>('POST', '/api/requests', {
        name: name.trim(),
        email: email.trim(),
        answers,
        all,
        parts: payloadParts(),
        accepted,
      });
      window.scrollTo({ top: 0, behavior: 'smooth' });
    } catch (err) {
      serverError = (err as Error).message;
      requestAnimationFrame(() => document.getElementById('server-error')?.scrollIntoView({ block: 'center', behavior: 'smooth' }));
    } finally {
      submitting = false;
    }
  }

  const estimateFor = (part: Part) => estimate?.parts.find((p) => p.draft === part.draft?.id);
</script>

{#if submitted}
  <Card>
    <CardContent class="flex flex-col items-start gap-4 py-2">
      <div class="flex items-center gap-3">
        <CircleCheckIcon class="size-8 shrink-0 text-success" />
        <div>
          <h1 class="text-xl font-semibold">Request {submitted.label} received</h1>
          <p class="text-sm text-muted-foreground">Thank you. Staff look at every request before it prints.</p>
        </div>
      </div>
      {#if submitted.confirming}
        <Alert variant="info">
          <AlertTitle>Confirm your e-mail address</AlertTitle>
          <AlertDescription>We sent a link to {email}. Staff see your request once you open it.</AlertDescription>
        </Alert>
      {:else if submitted.mailed}
        <p class="text-sm">We e-mailed you a tracking link. Every update arrives in the same e-mail thread.</p>
      {/if}
      {#if submitted.link}
        <div class="flex w-full flex-col gap-2">
          <p class="text-sm text-muted-foreground">Your tracking link. Anyone with it can see the request, so keep it to yourself.</p>
          <div class="flex flex-wrap gap-2">
            <LinkButton href={submitted.link}>Open the tracking page</LinkButton>
            <Button variant="secondary" onclick={() => navigator.clipboard?.writeText(submitted!.link!).then(() => toast.success('Link copied'))}>Copy the link</Button>
          </div>
        </div>
      {/if}
      <LinkButton href="/" variant="ghost">Send another request</LinkButton>
    </CardContent>
  </Card>
{:else}
  <form class="flex flex-col gap-6" novalidate onsubmit={submit}>
    <div class="flex flex-col gap-2">
      <PageHeader title={spec.title} />
      {#if spec.intro}<p class="max-w-prose whitespace-pre-line text-sm text-muted-foreground">{spec.intro}</p>{/if}
      <p class="text-xs text-muted-foreground">Questions marked * need an answer.</p>
    </div>

    <Card>
      <CardHeader>
        <CardTitle>About you</CardTitle>
      </CardHeader>
      <CardContent class="grid gap-4 @lg:grid-cols-2">
        <Field
          label="Your name *"
          error={errors.name}
          control={Input}
          controlProps={{ value: name, autocomplete: 'name', oninput: (e: Event) => { name = (e.currentTarget as HTMLInputElement).value; delete errors.name; } }}
        />
        <Field
          label="E-mail *"
          description={config.email ? 'You are signed in with this address.' : domains.length ? `Your ${domains.map((d) => '@' + d).join(' or ')} address. Updates go here.` : 'Updates go here.'}
          error={errors.email}
          control={Input}
          controlProps={{ type: 'email', value: email, autocomplete: 'email', readonly: !!config.email, oninput: (e: Event) => { email = (e.currentTarget as HTMLInputElement).value; delete errors.email; } }}
        />
        {#each requestFields as field (field.id)}
          <div class={field.type === 'textarea' || field.type === 'multiselect' || field.type === 'checkbox' ? '@lg:col-span-2' : ''}>
            <Question {field} value={answers[field.id]} error={errors[field.id]} onchange={(v) => setAnswer(field.id, v)} />
          </div>
        {/each}
      </CardContent>
    </Card>

    <Card>
      <CardHeader>
        <CardTitle>Models</CardTitle>
        <CardDescription>
          {config.extensions.join(', ')} · up to {config.max_files} files, {config.max_upload_mib} MiB together. Each file is one part; set how many copies below.
        </CardDescription>
      </CardHeader>
      <CardContent class="flex flex-col gap-3">
        {#if parts.length < config.max_files}
          <FileDropzone accept={config.extensions.join(',')} onFiles={addFiles} compact={parts.length > 0} label="Add model files" />
        {/if}
        {#if errors.files}<p role="alert" class="text-sm text-destructive-text">{errors.files}</p>{/if}

        {#each parts as part (part.key)}
          {@const pe = estimateFor(part)}
          <Card density="compact" tone={part.error ? 'critical' : 'surface'}>
            <CardContent class="flex flex-col gap-3">
              <div class="flex flex-col gap-3 sm:flex-row">
              {#if part.draft && previewable(part.name)}
                <ModelPreview
                  url="/api/drafts/{encodeURIComponent(part.draft.id)}/mesh"
                  label={part.name}
                  colour={colourOf(part)}
                />
              {/if}
              <div class="flex min-w-0 flex-1 flex-col gap-3">
              <div class="flex items-start gap-3">
                <FileBoxIcon class="mt-0.5 size-5 shrink-0 text-muted-foreground" />
                <div class="min-w-0 flex-1">
                  <div class="flex flex-wrap items-baseline gap-x-2">
                    <span class="truncate font-medium">{part.name}</span>
                    <span class="text-xs text-muted-foreground">{bytes(part.size)}</span>
                    {#if part.custom}<Badge size="sm" variant="info">Own settings</Badge>{/if}
                  </div>
                  {#if part.error}
                    <p class="text-sm text-destructive-text">{part.error}</p>
                  {:else if !part.draft}
                    <div class="mt-1.5 flex items-center gap-2">
                      <Progress class="flex-1" size="sm" value={Math.round(part.progress * 100)} max={100} aria-label="Uploading {part.name}" />
                      <span class="w-10 text-right text-xs tabular-nums text-muted-foreground">{Math.round(part.progress * 100)}%</span>
                    </div>
                  {:else}
                    <p class="truncate text-sm text-muted-foreground">{summary(part)}</p>
                  {/if}
                  {#if pe && !estimateStale}
                    <p class="mt-0.5 text-xs text-muted-foreground">
                      {#if pe.state === 'done'}Estimate: {duration(pe.seconds)} · {grams(pe.grams)}
                      {:else if pe.state === 'pending'}Estimating…
                      {:else}{pe.detail}{/if}
                    </p>
                  {/if}
                </div>
                <Button size="icon-sm" variant="ghost" label="Remove {part.name}" onclick={() => removePart(part)}>
                  <XIcon />
                </Button>
              </div>

              {#if part.draft && partFields.length > 0}
                <div class="flex items-center gap-2">
                  <Switch
                    id="custom-{part.key}"
                    size="sm"
                    checked={part.custom}
                    onCheckedChange={(on) => {
                      part.custom = on;
                      if (!on) part.own = {};
                      staleEstimate();
                    }}
                  />
                  <Label for="custom-{part.key}" class="font-normal">
                    <SlidersHorizontalIcon class="inline size-3.5 align-[-2px]" /> Customize this part
                  </Label>
                </div>
              {/if}
              </div>
              </div>
              {#if part.draft && partFields.length > 0}
                {#if part.custom}
                  <div class="grid gap-4 border-t border-border pt-3 @lg:grid-cols-2">
                    {#each partFields as field (field.id)}
                      <div class={field.type === 'material' || field.type === 'textarea' || field.type === 'multiselect' ? '@lg:col-span-2' : ''}>
                        <Question
                          {field}
                          idPrefix="p{part.key}-"
                          value={merged(part)[field.id]}
                          error={partErrors[part.key]?.[field.id]}
                          materials={config.materials}
                          anyName={config.any_material}
                          onchange={(v) => setOwn(part, field.id, v)}
                        />
                      </div>
                    {/each}
                  </div>
                {/if}
              {/if}
            </CardContent>
          </Card>
        {/each}
      </CardContent>
    </Card>

    {#if partFields.length > 0}
      <Card>
        <CardHeader>
          <CardTitle>Print settings</CardTitle>
          <CardDescription>For every part. Turn on “Customize this part” on a model to change it for that model only.</CardDescription>
        </CardHeader>
        <CardContent class="grid gap-4 @lg:grid-cols-2">
          {#each partFields as field (field.id)}
            <div class={field.type === 'material' || field.type === 'textarea' || field.type === 'multiselect' ? '@lg:col-span-2' : ''}>
              <Question
                {field}
                idPrefix="all-"
                value={all[field.id]}
                error={errors[`all.${field.id}`]}
                materials={config.materials}
                anyName={config.any_material}
                onchange={(v) => setAll(field.id, v)}
              />
            </div>
          {/each}
        </CardContent>
      </Card>
    {/if}

    <Card>
      <CardHeader>
        <CardTitle>Estimate</CardTitle>
        <CardDescription>
          {#if config.estimates}
            A slicer works out the print time and filament for your settings. It may take a minute per model.
          {:else}
            {config.estimates_note || 'Automatic estimates are off.'} Staff estimate your request after you send it.
          {/if}
        </CardDescription>
      </CardHeader>
      <CardContent class="flex flex-col gap-3">
        <div class="flex flex-wrap items-center gap-3">
          <Button
            variant="secondary"
            disabled={!config.estimates || uploading || ready.length === 0 || estimating}
            pending={estimating}
            onclick={calculate}
          >
            <CalculatorIcon />
            {estimate && !estimateStale ? 'Calculate again' : 'Calculate estimate'}
          </Button>
          {#if uploading}
            <span class="text-sm text-muted-foreground">Waiting for the uploads…</span>
          {:else if config.estimates && ready.length === 0}
            <span class="text-sm text-muted-foreground">Add a model first.</span>
          {/if}
        </div>
        {#if estimateError}
          <Alert variant="destructive"><AlertDescription>{estimateError}</AlertDescription></Alert>
        {/if}
        {#if estimate}
          <div class={['flex flex-col gap-1 rounded-md border border-border p-3', estimateStale && 'opacity-60']}>
            <div class="flex flex-wrap items-baseline gap-x-4 gap-y-1">
              <span class="text-sm text-muted-foreground">Total</span>
              <span class="text-lg font-semibold tabular-nums">{duration(estimate.seconds)}</span>
              <span class="text-lg font-semibold tabular-nums">{grams(estimate.grams)}</span>
              {#if !estimate.done}<Spinner size="sm" />{/if}
            </div>
            {#if estimate.partial && estimate.done}
              <p class="text-xs text-muted-foreground">Some models have no automatic estimate; staff add one.</p>
            {/if}
            {#if estimateStale}
              <p class="text-xs text-warning-text">The settings changed. Calculate again for a current estimate.</p>
            {/if}
          </div>
        {/if}
      </CardContent>
    </Card>

    {#if spec.terms}
      <Card>
        <CardContent class="flex flex-col gap-3">
          <p class="whitespace-pre-line text-sm text-muted-foreground">{spec.terms}</p>
          <div class="flex items-start gap-2">
            <Checkbox id="terms" checked={accepted} onCheckedChange={(on) => { accepted = on === true; delete errors.terms; }} aria-invalid={errors.terms ? true : undefined} class="mt-0.5" />
            <Label for="terms" class="leading-snug font-normal">I accept these terms *</Label>
          </div>
          {#if errors.terms}<p role="alert" class="text-sm text-destructive-text">{errors.terms}</p>{/if}
        </CardContent>
      </Card>
    {/if}

    {#if serverError}
      <Alert id="server-error" variant="destructive">
        <AlertTitle>The request was not sent</AlertTitle>
        <AlertDescription>{serverError}</AlertDescription>
      </Alert>
    {/if}

    <div class="flex flex-wrap items-center gap-3">
      <Button type="submit" size="lg" pending={submitting} disabled={submitting || uploading}>Send the request</Button>
      {#if uploading}<span class="text-sm text-muted-foreground">Waiting for the uploads to finish…</span>{/if}
    </div>
  </form>
{/if}
