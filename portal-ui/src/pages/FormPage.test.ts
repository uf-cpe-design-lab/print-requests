import { render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { Config, FormEstimate, FormField } from '../lib/types';
import { deferred, json, mockFetch } from '../test/fetch';
import { ANY, config, formSpec, builtinFields, modelFile } from '../test/fixtures';
import { withToaster } from '../test/render';
import { choose } from '../test/select';
import { autoDrafts, FakeXHR, mockXHR } from '../test/xhr';
import FormPage from './FormPage.svelte';

const MESH = { vertices: [0, 0, 0, 1, 0, 0, 0, 1, 0], triangles: [0, 1, 2], parts: [], bounds: { x: 20, y: 10, z: 5 }, simplified: false, triangles_total: 1 };

const SUBMITTED = { label: 'PR-0042', mailed: true, confirming: false, link: 'https://prints.example.edu/r/s3cret' };

let routes: Record<string, unknown>;

beforeEach(() => {
  mockXHR();
  autoDrafts();
  routes = {
    '/api/drafts/draft-1/mesh': MESH,
    '/api/drafts/draft-2/mesh': MESH,
    '/api/drafts/draft-3/mesh': MESH,
    'DELETE /api/drafts/draft-1': new Response(null, { status: 204 }),
    'DELETE /api/drafts/draft-2': new Response(null, { status: 204 }),
    'POST /api/requests': SUBMITTED,
  };
});

function form(over: Partial<Config> = {}, extraRoutes: Record<string, unknown> = {}) {
  const net = mockFetch({ ...routes, ...extraRoutes });
  withToaster();
  const result = render(FormPage, { config: config(over) });
  return { ...result, ...net, user: userEvent.setup() };
}

const dropzone = () => screen.getByLabelText('Add model files');

async function addModels(user: ReturnType<typeof userEvent.setup>, ...names: string[]) {
  await user.upload(dropzone(), names.map((n) => modelFile(n)));
}

/** The card of one uploaded part, found by its file name. */
const partCard = (name: string): HTMLElement => {
  const label = screen.getAllByText(name).find((el) => el.classList.contains('font-medium'));
  return label!.closest('[data-slot="card"]') as HTMLElement;
};

const settingsCard = () => screen.getByText('Print settings').closest('[data-slot="card"]') as HTMLElement;

async function fillAboutYou(user: ReturnType<typeof userEvent.setup>) {
  await user.type(screen.getByLabelText('Your name *'), 'Alice Example');
  await user.type(screen.getByLabelText('E-mail *'), 'alice@example.edu');
}

describe('FormPage: the form staff set up', () => {
  it('shows the title, intro, terms and every question in use', () => {
    form();
    expect(screen.getByRole('heading', { level: 1, name: 'Request a 3D print' })).toBeInTheDocument();
    expect(screen.getByText(/Send us the models you want printed\./)).toBeInTheDocument();
    expect(screen.getByText('Requests are usually resolved within 5 business days.')).toBeInTheDocument();
    expect(screen.getByRole('checkbox', { name: 'I accept these terms *' })).not.toBeChecked();
    expect(screen.getByText('Questions marked * need an answer.')).toBeInTheDocument();
    for (const label of ['Your name *', 'E-mail *', 'Project title', 'Team or project', 'Needed by', 'Comments']) {
      expect(screen.getByLabelText(label)).toBeInTheDocument();
    }
    const settings = settingsCard();
    expect(within(settings).getByRole('group', { name: 'Material' })).toBeInTheDocument();
    expect(within(settings).getByLabelText('Layer height')).toHaveTextContent('0.15 mm (standard)');
    expect(within(settings).getByLabelText('Infill')).toHaveTextContent('15%');
    expect(within(settings).getByLabelText('Supports')).toHaveTextContent('No supports');
    expect(within(settings).getByLabelText('Copies *')).toHaveValue(1);
    expect(within(settings).getByLabelText('Description')).toHaveValue('');
  });

  it('starts with no material chosen, "No preference" only offered', () => {
    form();
    const material = within(settingsCard()).getByRole('group', { name: 'Material' });
    expect(within(material).getByRole('button', { name: 'No preference' })).toHaveAttribute('aria-pressed', 'false');
    expect(within(material).queryByRole('list', { name: 'Chosen materials, in order' })).not.toBeInTheDocument();
  });

  it('leaves out questions staff turned off and draws custom ones', () => {
    const fields: FormField[] = [
      ...builtinFields().map((f) => (f.id === 'group' || f.id === 'infill' ? { ...f, off: true } : f)),
      { id: 'budget', type: 'select', scope: 'request', label: 'Budget code', required: true, options: [{ value: 'a', label: 'Department A' }] },
      { id: 'sand', type: 'checkbox', scope: 'part', label: 'Sand the supports away' },
    ];
    form({ form: formSpec({ fields }) });
    expect(screen.queryByLabelText('Team or project')).not.toBeInTheDocument();
    expect(screen.queryByLabelText('Infill')).not.toBeInTheDocument();
    expect(screen.getByLabelText('Budget code *')).toBeInTheDocument();
    expect(within(settingsCard()).getByRole('checkbox', { name: 'Sand the supports away' })).toBeInTheDocument();
  });

  it('has no print settings card when there are no part questions', () => {
    form({ form: formSpec({ fields: builtinFields().map((f) => (f.scope === 'part' ? { ...f, off: true } : f)) }) });
    expect(screen.queryByText('Print settings')).not.toBeInTheDocument();
  });

  it('has no terms to accept when staff set none', () => {
    form({ form: formSpec({ terms: '' }) });
    expect(screen.queryByRole('checkbox', { name: /accept these terms/ })).not.toBeInTheDocument();
  });

  it('says the file types, how many files and how large', () => {
    form({ extensions: ['.stl', '.3mf'], max_files: 3, max_upload_mib: 20 });
    expect(screen.getByText(/\.stl, \.3mf · up to 3 files, 20 MiB together\./)).toBeInTheDocument();
    expect(dropzone()).toHaveAttribute('accept', '.stl,.3mf');
  });

  it('fills in and locks the e-mail of a signed-in requester', () => {
    form({ email: 'alice@example.edu' });
    const email = screen.getByLabelText('E-mail *');
    expect(email).toHaveValue('alice@example.edu');
    expect(email).toHaveAttribute('readonly');
    expect(email).toHaveAccessibleDescription('You are signed in with this address.');
  });

  it('names the allowed e-mail domains', () => {
    form({ allowed_domains: ['example.edu', 'example.org'] });
    expect(screen.getByLabelText('E-mail *')).toHaveAccessibleDescription('Your @example.edu or @example.org address. Updates go here.');
  });
});

describe('FormPage: models', () => {
  it('uploads each file as it is picked, showing progress', async () => {
    FakeXHR.auto = undefined;
    const { user } = form();
    await addModels(user, 'bracket.stl');
    const xhr = FakeXHR.all[0]!;
    expect(xhr.url).toBe('/api/drafts');
    expect(xhr.headers['X-File-Name']).toBe('bracket.stl');
    const progress = screen.getByRole('progressbar', { name: 'Uploading bracket.stl' });
    xhr.progress(40, 100);
    await waitFor(() => expect(within(partCard('bracket.stl')).getByText('40%')).toBeInTheDocument());
    expect(progress).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Send the request' })).toBeDisabled();
    expect(screen.getByText('Waiting for the uploads to finish…')).toBeInTheDocument();
    xhr.respond(200, { id: 'draft-1', name: 'bracket.stl', size: 1024, sha256: 'abc' });
    await waitFor(() => expect(screen.queryByRole('progressbar', { name: 'Uploading bracket.stl' })).not.toBeInTheDocument());
    expect(screen.getByRole('button', { name: 'Send the request' })).toBeEnabled();
  });

  it('adds several parts, each with its size, settings summary and 3D preview', async () => {
    const { user, calls } = form();
    await user.upload(dropzone(), [modelFile('bracket.stl', 2048), modelFile('lid.3mf', 3 * 1024 * 1024), modelFile('clip.step', 500)]);
    expect(await within(partCard('bracket.stl')).findByText('0.15 mm (standard) · 15% · No supports · ×1')).toBeInTheDocument();
    expect(within(partCard('bracket.stl')).getByText('2 KB')).toBeInTheDocument();
    expect(within(partCard('lid.3mf')).getByText('3.0 MB')).toBeInTheDocument();
    expect(within(partCard('clip.step')).getByText('500 B')).toBeInTheDocument();
    // STL, OBJ and 3MF get a preview; a STEP file does not.
    await waitFor(() => expect(calls.filter((c) => c.path.endsWith('/mesh')).map((c) => c.path)).toEqual(['/api/drafts/draft-1/mesh', '/api/drafts/draft-2/mesh']));
    expect(await within(partCard('bracket.stl')).findByText('20 × 10 × 5 mm')).toBeInTheDocument();
    expect(within(partCard('clip.step')).queryByText(/mm$/)).not.toBeInTheDocument();
  });

  it('removes a part, deleting its draft', async () => {
    const { user, of } = form();
    await addModels(user, 'bracket.stl');
    await within(partCard('bracket.stl')).findByText(/×1/);
    await user.click(screen.getByRole('button', { name: 'Remove bracket.stl' }));
    expect(screen.queryByText('bracket.stl')).not.toBeInTheDocument();
    await waitFor(() => expect(of('DELETE', '/api/drafts/draft-1')).toHaveLength(1));
  });

  it('aborts the upload of a part removed while it uploads', async () => {
    FakeXHR.auto = undefined;
    const { user, of } = form();
    await addModels(user, 'bracket.stl');
    await user.click(screen.getByRole('button', { name: 'Remove bracket.stl' }));
    expect(FakeXHR.all[0]!.aborted).toBe(true);
    expect(screen.queryByText('bracket.stl')).not.toBeInTheDocument();
    expect(of('DELETE', '/api/drafts')).toHaveLength(0);
  });

  it('shows why an upload failed and will not send until it is removed', async () => {
    FakeXHR.auto = () => ({ status: 413, body: { error: 'the file is larger than 50 MiB' } });
    const { user, of } = form({ form: formSpec({ terms: '' }) });
    await addModels(user, 'huge.stl');
    expect(await within(partCard('huge.stl')).findByText('the file is larger than 50 MiB')).toBeInTheDocument();
    await fillAboutYou(user);
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
    expect(screen.getByText('Remove the files that did not upload.')).toBeInTheDocument();
    expect(of('POST', '/api/requests')).toHaveLength(0);
  });
});

describe('FormPage: upload limits', () => {
  it('refuses a file over the size limit before uploading it', async () => {
    const { user } = form({ max_upload_mib: 1 });
    await user.upload(dropzone(), [modelFile('big.stl', 2 * 1024 * 1024), modelFile('small.stl', 1024)]);
    expect(await screen.findByText('big.stl is larger than 1 MiB.')).toBeInTheDocument();
    expect(FakeXHR.all.map((x) => x.headers['X-File-Name'])).toEqual(['small.stl']);
    expect(screen.getByText('small.stl')).toBeInTheDocument();
  });

  it('takes only as many files as there is room for, and hides the drop zone when full', async () => {
    const { user } = form({ max_files: 2 });
    await addModels(user, 'a.stl', 'b.stl', 'c.stl');
    expect(await screen.findByText('Only the first 2 file(s) were added; a request carries at most 2.')).toBeInTheDocument();
    expect(FakeXHR.all).toHaveLength(2);
    expect(screen.queryByText('c.stl')).not.toBeInTheDocument();
    expect(screen.queryByLabelText('Add model files')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Remove a.stl' }));
    expect(screen.getByLabelText('Add model files')).toBeInTheDocument();
  });

  it('turns down a file of a type it does not take', async () => {
    form({ extensions: ['.stl'] });
    // A drop skips the input's accept, so the zone checks every file again.
    const user = userEvent.setup({ applyAccept: false });
    await user.upload(dropzone(), [modelFile('notes.txt'), modelFile('part.stl')]);
    expect(FakeXHR.all.map((x) => x.headers['X-File-Name'])).toEqual(['part.stl']);
    expect(screen.queryByText('notes.txt', { selector: '.font-medium' })).not.toBeInTheDocument();
  });
});

describe('FormPage: settings for every part and for one', () => {
  it('applies the print settings to every part', async () => {
    const { user } = form();
    await addModels(user, 'a.stl', 'b.stl');
    await within(partCard('b.stl')).findByText(/×1/);
    const settings = settingsCard();
    await user.click(within(settings).getByRole('button', { name: 'Prusament PLA Galaxy Black, PLA' }));
    await user.click(within(settings).getByRole('button', { name: 'No preference' }));
    await choose(user, within(settings).getByLabelText('Layer height'), '0.20 mm (draft)');
    const copies = within(settings).getByLabelText('Copies *');
    await user.clear(copies);
    await user.type(copies, '3');
    for (const name of ['a.stl', 'b.stl']) {
      expect(within(partCard(name)).getByText('Prusament PLA Galaxy Black (+1) · 0.20 mm (draft) · 15% · No supports · ×3')).toBeInTheDocument();
    }
  });

  it('gives one part its own materials, backups, layer height, infill, supports, copies and description', async () => {
    const { user, of } = form({ form: formSpec({ terms: '' }) });
    await addModels(user, 'a.stl', 'b.stl');
    await within(partCard('b.stl')).findByText(/×1/);

    const card = partCard('b.stl');
    expect(within(partCard('a.stl')).queryByText('Own settings')).not.toBeInTheDocument();
    await user.click(within(card).getByRole('switch', { name: 'Customize this part' }));
    expect(within(card).getByText('Own settings')).toBeInTheDocument();

    const material = within(card).getByRole('group', { name: 'Material' });
    await user.click(within(material).getByRole('button', { name: 'Prusament PLA Prusa Orange, PLA' }));
    await user.click(within(material).getByRole('button', { name: 'Prusament PETG Signal White, PETG' }));
    await user.click(within(material).getByRole('button', { name: 'No preference' }));
    await user.click(within(material).getByRole('button', { name: 'Move Prusament PETG Signal White earlier' }));
    expect(within(material).getAllByRole('listitem').map((li) => li.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
      expect.stringMatching(/^1st Prusament PETG Signal White/),
      expect.stringMatching(/^Backup 1 Prusament PLA Prusa Orange/),
      expect.stringMatching(/^Backup 2 No preference/),
    ]);
    await choose(user, within(card).getByLabelText('Layer height'), '0.12 mm (fine)');
    await choose(user, within(card).getByLabelText('Infill'), '40%');
    await choose(user, within(card).getByLabelText('Supports'), 'Everywhere');
    const copies = within(card).getByLabelText('Copies *');
    await user.clear(copies);
    await user.type(copies, '4');
    await user.type(within(card).getByLabelText('Description'), 'Flat side down');

    expect(within(card).getByText('Prusament PETG Signal White (+2) · 0.12 mm (fine) · 40% · Everywhere · ×4')).toBeInTheDocument();
    // The other part keeps the settings for every part.
    expect(within(partCard('a.stl')).getByText('0.15 mm (standard) · 15% · No supports · ×1')).toBeInTheDocument();

    await fillAboutYou(user);
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
    await waitFor(() => expect(of('POST', '/api/requests')).toHaveLength(1));
    const body = of('POST', '/api/requests')[0]!.body as { parts: unknown[]; all: Record<string, unknown> };
    expect(body.parts).toEqual([
      { draft: 'draft-1', own: {} },
      {
        draft: 'draft-2',
        own: {
          material: ['Prusament PETG Signal White', 'Prusament PLA Prusa Orange', ANY],
          layer_height: '0.12',
          infill: '40',
          supports: 'everywhere',
          copies: '4',
          description: 'Flat side down',
        },
      },
    ]);
    expect(body.all).toMatchObject({ material: [], layer_height: '0.15', infill: '15', supports: 'none', copies: '1', description: '' });
  });

  it('keeps no own answer that is the same as the one for every part', async () => {
    const { user, of } = form({ form: formSpec({ terms: '' }) });
    await addModels(user, 'a.stl');
    await within(partCard('a.stl')).findByText(/×1/);
    const card = partCard('a.stl');
    await user.click(within(card).getByRole('switch', { name: 'Customize this part' }));
    await choose(user, within(card).getByLabelText('Infill'), '40%');
    await choose(user, within(card).getByLabelText('Infill'), '15%');
    await fillAboutYou(user);
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
    await waitFor(() => expect(of('POST', '/api/requests')).toHaveLength(1));
    expect((of('POST', '/api/requests')[0]!.body as { parts: unknown[] }).parts).toEqual([{ draft: 'draft-1', own: {} }]);
  });

  it('drops a part’s own settings when customizing is turned off', async () => {
    const { user, of } = form({ form: formSpec({ terms: '' }) });
    await addModels(user, 'a.stl');
    await within(partCard('a.stl')).findByText(/×1/);
    const card = partCard('a.stl');
    const toggle = within(card).getByRole('switch', { name: 'Customize this part' });
    await user.click(toggle);
    await choose(user, within(card).getByLabelText('Infill'), '100%');
    expect(within(card).getByText(/· 100% ·/)).toBeInTheDocument();
    await user.click(toggle);
    expect(within(card).queryByLabelText('Infill')).not.toBeInTheDocument();
    expect(within(card).getByText('0.15 mm (standard) · 15% · No supports · ×1')).toBeInTheDocument();
    await fillAboutYou(user);
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
    await waitFor(() => expect(of('POST', '/api/requests')).toHaveLength(1));
    expect((of('POST', '/api/requests')[0]!.body as { parts: unknown[] }).parts).toEqual([{ draft: 'draft-1', own: {} }]);
  });

  it('labels "No preference" by name in the summary', async () => {
    const { user } = form();
    await addModels(user, 'a.stl');
    await within(partCard('a.stl')).findByText(/×1/);
    await user.click(within(settingsCard()).getByRole('button', { name: 'No preference' }));
    expect(within(partCard('a.stl')).getByText('No preference · 0.15 mm (standard) · 15% · No supports · ×1')).toBeInTheDocument();
  });
});

describe('FormPage: estimates', () => {
  const pending = (): FormEstimate => ({
    id: 'e1',
    done: false,
    parts: [{ draft: 'draft-1', name: 'a.stl', state: 'pending' }],
    seconds: 0,
    grams: 0,
    partial: false,
  });
  const done = (over: Partial<FormEstimate> = {}): FormEstimate => ({
    id: 'e1',
    done: true,
    parts: [{ draft: 'draft-1', name: 'a.stl', state: 'done', seconds: 5400, grams: 42 }],
    seconds: 5400,
    grams: 42,
    partial: false,
    ...over,
  });

  it('waits for a model before it can calculate', () => {
    form();
    expect(screen.getByRole('button', { name: 'Calculate estimate' })).toBeDisabled();
    expect(screen.getByText('Add a model first.')).toBeInTheDocument();
  });

  it('waits for the uploads to finish', async () => {
    FakeXHR.auto = undefined;
    const { user } = form();
    await addModels(user, 'a.stl');
    expect(screen.getByRole('button', { name: 'Calculate estimate' })).toBeDisabled();
    expect(screen.getByText('Waiting for the uploads…')).toBeInTheDocument();
    expect(screen.queryByText('Add a model first.')).not.toBeInTheDocument();
  });

  it('cannot calculate when estimates are off, and says why', async () => {
    const { user } = form({ estimates: false, estimates_note: 'The slicer is not set up yet.' });
    await addModels(user, 'a.stl');
    await within(partCard('a.stl')).findByText(/×1/);
    expect(screen.getByRole('button', { name: 'Calculate estimate' })).toBeDisabled();
    expect(screen.getByText('The slicer is not set up yet. Staff estimate your request after you send it.')).toBeInTheDocument();
  });

  it('says automatic estimates are off when there is no note', () => {
    form({ estimates: false });
    expect(screen.getByText('Automatic estimates are off. Staff estimate your request after you send it.')).toBeInTheDocument();
  });

  it('sends the settings, shows the pending state, then the time and filament per part and in total', async () => {
    const { user, of } = form({}, { 'POST /api/estimates': { id: 'e1' }, '/api/estimates/e1': [pending(), done()] });
    await addModels(user, 'a.stl');
    await within(partCard('a.stl')).findByText(/×1/);
    await user.click(screen.getByRole('button', { name: 'Calculate estimate' }));

    expect(await within(partCard('a.stl')).findByText('Estimating…')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Calculate/ })).toHaveAttribute('aria-busy', 'true');
    expect(of('POST', '/api/estimates')[0]!.body).toEqual({
      all: expect.objectContaining({ layer_height: '0.15', copies: '1' }),
      parts: [{ draft: 'draft-1', own: {} }],
    });

    // It asks again every 1.5 s until the estimate is done.
    expect(await within(partCard('a.stl')).findByText('Estimate: 1 h 30 min · 42 g', {}, { timeout: 4000 })).toBeInTheDocument();
    expect(of('GET', '/api/estimates/e1')).toHaveLength(2);
    expect(screen.getByText('Total').parentElement).toHaveTextContent(/^Total\s*1 h 30 min\s*42 g$/);
    expect(screen.getByRole('button', { name: 'Calculate again' })).toBeEnabled();
  });

  it('says why a part has no estimate, such as being too big, and that staff add one', async () => {
    const { user } = form({}, {
      'POST /api/estimates': { id: 'e1' },
      '/api/estimates/e1': done({
        parts: [{ draft: 'draft-1', name: 'a.stl', state: 'failed', detail: 'No automatic estimate: the model does not fit the print bed' }],
        seconds: 0,
        grams: 0,
        partial: true,
      }),
    });
    await addModels(user, 'a.stl');
    await within(partCard('a.stl')).findByText(/×1/);
    await user.click(screen.getByRole('button', { name: 'Calculate estimate' }));
    expect(await within(partCard('a.stl')).findByText('No automatic estimate: the model does not fit the print bed')).toBeInTheDocument();
    expect(screen.getByText('Some models have no automatic estimate; staff add one.')).toBeInTheDocument();
    expect(screen.getByText('Total').parentElement).toHaveTextContent(/^Total\s*—\s*—$/);
  });

  it('shows an error when the estimate cannot start', async () => {
    const { user } = form({}, { 'POST /api/estimates': json(503, { error: 'The slicer is busy. Try again in a minute.' }) });
    await addModels(user, 'a.stl');
    await within(partCard('a.stl')).findByText(/×1/);
    await user.click(screen.getByRole('button', { name: 'Calculate estimate' }));
    expect(await screen.findByText('The slicer is busy. Try again in a minute.')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Calculate estimate' })).toBeEnabled();
  });

  it('shows an error when asking for the estimate fails', async () => {
    const { user } = form({}, { 'POST /api/estimates': { id: 'e1' }, '/api/estimates/e1': json(404, { error: 'That estimate is gone.' }) });
    await addModels(user, 'a.stl');
    await within(partCard('a.stl')).findByText(/×1/);
    await user.click(screen.getByRole('button', { name: 'Calculate estimate' }));
    expect(await screen.findByText('That estimate is gone.')).toBeInTheDocument();
  });

  it('marks the estimate stale when a setting changes', async () => {
    const { user } = form({}, { 'POST /api/estimates': { id: 'e1' }, '/api/estimates/e1': done() });
    await addModels(user, 'a.stl');
    await within(partCard('a.stl')).findByText(/×1/);
    await user.click(screen.getByRole('button', { name: 'Calculate estimate' }));
    await within(partCard('a.stl')).findByText('Estimate: 1 h 30 min · 42 g');
    await choose(user, within(settingsCard()).getByLabelText('Infill'), '40%');
    expect(screen.getByText('The settings changed. Calculate again for a current estimate.')).toBeInTheDocument();
    expect(within(partCard('a.stl')).queryByText(/^Estimate:/)).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Calculate estimate' })).toBeEnabled();
  });

  it('marks the estimate stale when a part is added or removed', async () => {
    const { user } = form({}, { 'POST /api/estimates': { id: 'e1' }, '/api/estimates/e1': done() });
    await addModels(user, 'a.stl');
    await within(partCard('a.stl')).findByText(/×1/);
    await user.click(screen.getByRole('button', { name: 'Calculate estimate' }));
    await within(partCard('a.stl')).findByText('Estimate: 1 h 30 min · 42 g');
    await addModels(user, 'b.stl');
    expect(screen.getByText('The settings changed. Calculate again for a current estimate.')).toBeInTheDocument();
  });
});

describe('FormPage: checks before sending', () => {
  it('lists what is missing next to each question and sends nothing', async () => {
    const { user, of } = form();
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
    expect(screen.getByText('Your name is missing.')).toBeInTheDocument();
    expect(screen.getByText('Your e-mail address is missing.')).toBeInTheDocument();
    expect(screen.getByText('Add at least one model file.')).toBeInTheDocument();
    expect(screen.getByText('Accept the terms to send the request.')).toBeInTheDocument();
    expect(screen.getByLabelText('Your name *')).toHaveAttribute('aria-invalid', 'true');
    expect(screen.getByRole('checkbox', { name: 'I accept these terms *' })).toHaveAttribute('aria-invalid', 'true');
    expect(of('POST', '/api/requests')).toHaveLength(0);
  });

  it('clears an error as the answer is given', async () => {
    const { user } = form();
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
    await user.type(screen.getByLabelText('Your name *'), 'A');
    expect(screen.queryByText('Your name is missing.')).not.toBeInTheDocument();
    await user.click(screen.getByRole('checkbox', { name: 'I accept these terms *' }));
    expect(screen.queryByText('Accept the terms to send the request.')).not.toBeInTheDocument();
  });

  it('wants an e-mail address that looks like one', async () => {
    const { user } = form();
    await user.type(screen.getByLabelText('E-mail *'), 'alice.example.edu');
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
    expect(screen.getByText('This is an e-mail address.')).toBeInTheDocument();
  });

  it('wants an address at an allowed domain, or one of its subdomains', async () => {
    const { user } = form({ allowed_domains: ['example.edu'] });
    const email = screen.getByLabelText('E-mail *');
    await user.type(email, 'alice@example.com');
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
    expect(screen.getByText('Use your @example.edu address.')).toBeInTheDocument();
    await user.clear(email);
    await user.type(email, 'alice@MAIL.Example.edu');
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
    expect(screen.queryByText('Use your @example.edu address.')).not.toBeInTheDocument();
    await user.clear(email);
    await user.type(email, 'alice@notexample.edu');
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
    expect(screen.getByText('Use your @example.edu address.')).toBeInTheDocument();
  });

  it('checks the custom request questions', async () => {
    const fields: FormField[] = [
      ...builtinFields(),
      { id: 'budget', type: 'text', scope: 'request', label: 'Budget code', required: true, pattern: '[A-Z]{2}-\\d{3}', pattern_hint: 'Like AB-123.' },
      { id: 'site', type: 'url', scope: 'request', label: 'Project page' },
      { id: 'agree', type: 'checkbox', scope: 'request', label: 'I will collect it', required: true },
    ];
    const { user } = form({ form: formSpec({ fields }) });
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
    expect(screen.getByLabelText('Budget code *')).toHaveAccessibleDescription('This needs an answer.');
    expect(screen.getByText('Tick this box to go on.')).toBeInTheDocument();
    await user.type(screen.getByLabelText('Budget code *'), 'ab123');
    await user.type(screen.getByLabelText('Project page'), 'example.edu');
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
    expect(screen.getByLabelText('Budget code *')).toHaveAccessibleDescription('Like AB-123.');
    expect(screen.getByLabelText('Project page')).toHaveAccessibleDescription('A link starting with https://');
  });

  it('checks the print settings for every part', async () => {
    const { user } = form();
    const copies = within(settingsCard()).getByLabelText('Copies *');
    await user.clear(copies);
    await user.type(copies, '60');
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
    expect(copies).toHaveAccessibleDescription('At most 50.');
    await user.clear(copies);
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
    expect(copies).toHaveAccessibleDescription('This needs an answer.');
  });

  it('checks the settings of a customized part next to that part', async () => {
    const { user, of } = form({ form: formSpec({ terms: '' }) });
    await addModels(user, 'a.stl', 'b.stl');
    await within(partCard('b.stl')).findByText(/×1/);
    const card = partCard('b.stl');
    await user.click(within(card).getByRole('switch', { name: 'Customize this part' }));
    const copies = within(card).getByLabelText('Copies *');
    await user.clear(copies);
    await user.type(copies, '2.5');
    await fillAboutYou(user);
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
    expect(copies).toHaveAccessibleDescription('In steps of 1.');
    expect(within(settingsCard()).getByLabelText('Copies *')).not.toHaveAttribute('aria-invalid');
    expect(of('POST', '/api/requests')).toHaveLength(0);
    await user.clear(copies);
    expect(copies).not.toHaveAttribute('aria-invalid');
    await user.type(copies, '2');
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
    await waitFor(() => expect(of('POST', '/api/requests')).toHaveLength(1));
  });

  it('does not check a part that is not customized', async () => {
    const fields = [...builtinFields(), { id: 'colour_note', type: 'text', scope: 'part', label: 'Colour note', max_length: 3 } as FormField];
    const { user, of } = form({ form: formSpec({ fields, terms: '' }) });
    await addModels(user, 'a.stl');
    await within(partCard('a.stl')).findByText(/×1/);
    await fillAboutYou(user);
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
    await waitFor(() => expect(of('POST', '/api/requests')).toHaveLength(1));
  });
});

describe('FormPage: sending', () => {
  async function fillAndSend(user: ReturnType<typeof userEvent.setup>) {
    await fillAboutYou(user);
    await user.type(screen.getByLabelText('Project title'), 'Camera mount');
    await user.type(screen.getByLabelText('Team or project'), 'Team 7');
    await addModels(user, 'mount.stl');
    await within(partCard('mount.stl')).findByText(/×1/);
    await user.click(screen.getByRole('checkbox', { name: 'I accept these terms *' }));
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
  }

  it('sends the answers, settings, parts and acceptance of the terms', async () => {
    const { user, of } = form();
    await fillAndSend(user);
    await waitFor(() => expect(of('POST', '/api/requests')).toHaveLength(1));
    const call = of('POST', '/api/requests')[0]!;
    expect(call.headers['X-Portal']).toBe('1');
    expect(call.body).toEqual({
      name: 'Alice Example',
      email: 'alice@example.edu',
      answers: { title: 'Camera mount', group: 'Team 7', needed_by: '', notes: '' },
      all: { material: [], layer_height: '0.15', infill: '15', supports: 'none', copies: '1', description: '' },
      parts: [{ draft: 'draft-1', own: {} }],
      accepted: true,
    });
  });

  it('trims the name and e-mail', async () => {
    const { user, of } = form({ form: formSpec({ terms: '' }) });
    await user.type(screen.getByLabelText('Your name *'), '  Alice Example ');
    await user.type(screen.getByLabelText('E-mail *'), ' alice@example.edu  ');
    await addModels(user, 'a.stl');
    await within(partCard('a.stl')).findByText(/×1/);
    await user.click(screen.getByRole('button', { name: 'Send the request' }));
    await waitFor(() => expect(of('POST', '/api/requests')).toHaveLength(1));
    expect(of('POST', '/api/requests')[0]!.body).toMatchObject({ name: 'Alice Example', email: 'alice@example.edu', accepted: false });
  });

  it('shows the request’s label and the tracking link, which can be copied', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    const { user } = form();
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    await fillAndSend(user);
    expect(await screen.findByRole('heading', { name: 'Request PR-0042 received' })).toBeInTheDocument();
    expect(screen.getByText('We e-mailed you a tracking link. Every update arrives in the same e-mail thread.')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open the tracking page' })).toHaveAttribute('href', 'https://prints.example.edu/r/s3cret');
    expect(screen.getByRole('link', { name: 'Send another request' })).toHaveAttribute('href', '/');
    await user.click(screen.getByRole('button', { name: 'Copy the link' }));
    expect(writeText).toHaveBeenCalledWith('https://prints.example.edu/r/s3cret');
    expect(await screen.findByText('Link copied')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Send the request' })).not.toBeInTheDocument();
  });

  it('asks a requester to confirm their address when the server says so', async () => {
    const { user } = form({}, { 'POST /api/requests': { label: 'PR-0043', mailed: true, confirming: true } });
    await fillAndSend(user);
    expect(await screen.findByText('Confirm your e-mail address')).toBeInTheDocument();
    expect(screen.getByText('We sent a link to alice@example.edu. Staff see your request once you open it.')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Copy the link' })).not.toBeInTheDocument();
  });

  it('shows the tracking link without mail', async () => {
    const { user } = form({ mail: false }, { 'POST /api/requests': { label: 'PR-0044', mailed: false, confirming: false, link: '/r/abc' } });
    await fillAndSend(user);
    expect(await screen.findByRole('heading', { name: 'Request PR-0044 received' })).toBeInTheDocument();
    expect(screen.queryByText(/We e-mailed you/)).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open the tracking page' })).toHaveAttribute('href', '/r/abc');
  });

  it('shows the server’s refusal and keeps the form', async () => {
    const { user } = form({}, { 'POST /api/requests': json(400, { error: '"Prusament PLA Prusa Orange" is not offered now. Choose another material' }) });
    await fillAndSend(user);
    expect(await screen.findByText('The request was not sent')).toBeInTheDocument();
    expect(screen.getByText('"Prusament PLA Prusa Orange" is not offered now. Choose another material')).toBeInTheDocument();
    expect(screen.getByLabelText('Your name *')).toHaveValue('Alice Example');
  });

  it('shows that it is sending and cannot be sent twice', async () => {
    const answer = deferred<unknown>();
    const { user, of } = form({}, { 'POST /api/requests': () => answer.promise });
    await fillAndSend(user);
    const button = screen.getByRole('button', { name: 'Send the request' });
    expect(button).toHaveAttribute('aria-busy', 'true');
    expect(button).toBeDisabled();
    await user.click(button);
    expect(of('POST', '/api/requests')).toHaveLength(1);
    answer.resolve(SUBMITTED);
    expect(await screen.findByText('Request PR-0042 received')).toBeInTheDocument();
  });
});
