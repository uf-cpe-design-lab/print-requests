import { render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { RequestView } from '../lib/types';
import { holdFakeApi, type FakeApi } from '../test/fake-api';
import { choice, entry, file, part, request } from '../test/fixtures';
import { showAll } from '../test/observers';
import { pillTexts, settle } from '../test/ui';
import RequestDetail from './request-detail.svelte';

// jsdom has no WebGL: the 3D preview's WebGL module draws nothing.
vi.mock('../../node_modules/@prusa/connect-ui/dist/primitives/model-viewer/viewer.js', () => ({
  createViewer: () => undefined,
  rgbOf: () => undefined,
  liftDark: (c: unknown) => c,
}));

const decisions = () => within(screen.getByRole('region', { name: 'Decision' }));

describe('RequestDetail', () => {
  let api: FakeApi;
  let onchange: ReturnType<typeof vi.fn<() => void>>;
  let open: ReturnType<typeof vi.fn>;

  const show = async (view: Partial<RequestView> = {}) => {
    api.request.mockResolvedValue(request(view));
    render(RequestDetail, { props: { id: 'r1', onchange } });
    await settle();
  };

  beforeEach(() => {
    ({ api } = holdFakeApi());
    onchange = vi.fn<() => void>();
    open = vi.fn();
    vi.stubGlobal('open', open);
    api.materials.mockResolvedValue({
      catalog: {
        ready: true,
        choices: [
          choice({ name: 'PLA Orange', type: 'PLA' }),
          choice({ name: 'PETG Blue', type: 'PETG', color: '#1050c0ff' }),
          choice({ name: '*', type: undefined, color: undefined }),
        ],
      },
      any_material: '*',
    });
  });

  describe('loading', () => {
    it('stands skeletons while the request is read', () => {
      api.request.mockReturnValue(new Promise(() => undefined));
      const { container } = render(RequestDetail, { props: { id: 'r1', onchange } });

      expect(container.querySelectorAll('[data-slot="skeleton"]')).toHaveLength(3);
      expect(api.request).toHaveBeenCalledWith('r1');
    });

    it('says why the request cannot be read', async () => {
      api.request.mockRejectedValue({ problem: { detail: 'No such request.' } });
      const { container } = render(RequestDetail, { props: { id: 'r1', onchange } });

      expect(await screen.findByText('No such request.')).toBeInTheDocument();
      expect(container.querySelector('[data-slot="skeleton"]')).toBeNull();
    });

    it('draws the request’s label, title, state and requester', async () => {
      await show({ group: 'Design team' });

      expect(screen.getByText('PR-1')).toBeInTheDocument();
      expect(screen.getByText('Bracket for the shelf')).toBeInTheDocument();
      expect(screen.getByText('New')).toBeInTheDocument();
      expect(screen.getByText('Alice Example')).toBeInTheDocument();
      expect(screen.getByRole('link', { name: 'alice@example.edu' })).toHaveAttribute('href', 'mailto:alice@example.edu');
      expect(screen.getByText('Design team')).toBeInTheDocument();
    });
  });

  describe('decisions', () => {
    it('offers the decisions the request can take next', async () => {
      await show({ next: ['approved', 'changes', 'rejected'] });

      expect(decisions().getAllByRole('button').map((b) => b.textContent.trim())).toEqual(['Approve', 'Ask for changes', 'Reject']);
    });

    it('approves with an optional message and e-mails the requester', async () => {
      const user = userEvent.setup();
      await show();
      api.decide.mockResolvedValue(request({ status: 'approved', status_label: 'Approved', next: ['canceled'] }));

      await user.click(decisions().getByRole('button', { name: 'Approve' }));
      const message = screen.getByRole('textbox', { name: 'Message to the requester' });
      expect(message).toHaveAttribute('placeholder', 'Optional message to the requester');

      await user.click(screen.getByRole('button', { name: 'Approve and e-mail Alice' }));

      expect(api.decide).toHaveBeenCalledWith('r1', 'approved', '');
      expect(onchange).toHaveBeenCalledOnce();
      expect(await screen.findByText('Approved')).toBeInTheDocument();
      expect(screen.queryByRole('textbox', { name: 'Message to the requester' })).toBeNull();
    });

    it.each([
      ['Reject', 'rejected'],
      ['Ask for changes', 'changes'],
      ['Cancel', 'canceled'],
    ])('needs a reason to %s', async (label, status) => {
      const user = userEvent.setup();
      await show({ next: ['approved', 'changes', 'rejected', 'canceled'] });
      api.decide.mockResolvedValue(request({ status }));

      await user.click(decisions().getByRole('button', { name: label }));
      const send = screen.getByRole('button', { name: `${label} and e-mail Alice` });
      const message = screen.getByRole('textbox', { name: 'Message to the requester' });
      expect(message).toHaveAttribute('placeholder', 'Tell the requester why (they get this by e-mail)');
      expect(send).toBeDisabled();

      await user.type(message, '   ');
      expect(send).toBeDisabled();
      await user.type(message, 'The model is too large.');
      expect(send).toBeEnabled();
      await user.click(send);

      expect(api.decide).toHaveBeenCalledWith('r1', status, '   The model is too large.');
    });

    it('lets go of a decision pressed again', async () => {
      const user = userEvent.setup();
      await show();

      await user.click(decisions().getByRole('button', { name: 'Reject' }));
      expect(screen.getByRole('textbox', { name: 'Message to the requester' })).toBeInTheDocument();
      await user.click(decisions().getByRole('button', { name: 'Reject' }));
      expect(screen.queryByRole('textbox', { name: 'Message to the requester' })).toBeNull();
    });

    it('keeps the decision and says why when it is refused', async () => {
      const user = userEvent.setup();
      await show();
      api.decide.mockRejectedValue({ problem: { detail: 'The request changed meanwhile.' } });

      await user.click(decisions().getByRole('button', { name: 'Approve' }));
      await user.type(screen.getByRole('textbox', { name: 'Message to the requester' }), 'Go ahead');
      await user.click(screen.getByRole('button', { name: 'Approve and e-mail Alice' }));

      expect(await screen.findByText('The request changed meanwhile.')).toBeInTheDocument();
      expect(screen.getByRole('textbox', { name: 'Message to the requester' })).toHaveValue('Go ahead');
      expect(onchange).not.toHaveBeenCalled();
    });

    it('offers no Approve for a request ready for pickup, only reopening it to reprint', async () => {
      await show({ status: 'ready', status_label: 'Ready for pickup', next: ['picked_up', 'approved', 'canceled'] });

      expect(decisions().queryByRole('button', { name: 'Approve' })).toBeNull();
      expect(decisions().getAllByRole('button').map((b) => b.textContent.trim())).toEqual(['Picked up', 'Reopen to reprint', 'Cancel']);
    });

    it('reopens a picked-up request to reprint', async () => {
      const user = userEvent.setup();
      await show({ status: 'picked_up', next: ['approved', 'completed'] });
      api.decide.mockResolvedValue(request({ status: 'approved' }));

      expect(decisions().queryByRole('button', { name: 'Approve' })).toBeNull();
      await user.click(decisions().getByRole('button', { name: 'Reopen to reprint' }));
      await user.click(screen.getByRole('button', { name: 'Reopen to reprint and e-mail Alice' }));

      expect(api.decide).toHaveBeenCalledWith('r1', 'approved', '');
    });

    describe('a request awaiting e-mail confirmation', () => {
      const UNCONFIRMED = { status: 'unconfirmed', status_label: 'Awaiting e-mail', next: ['submitted', 'canceled'] };
      const NOTE = 'Alice has not confirmed their e-mail address yet, so this request waits off the board. If you know who sent it, confirm it for them.';

      it('says the requester has not confirmed their e-mail address', async () => {
        await show(UNCONFIRMED);

        expect(screen.getByText(NOTE)).toBeInTheDocument();
        expect(screen.getByText('Awaiting e-mail')).toBeInTheDocument();
      });

      it('says nothing of it once confirmed', async () => {
        await show();

        expect(screen.queryByText(/has not confirmed their e-mail address/)).toBeNull();
      });

      it('falls back to the requester when there is no name', async () => {
        await show({ ...UNCONFIRMED, name: '' });

        expect(screen.getByText(/^The requester has not confirmed their e-mail address yet/)).toBeInTheDocument();
      });

      it('offers to confirm it for them, as the first thing to do', async () => {
        await show(UNCONFIRMED);

        expect(decisions().getAllByRole('button').map((b) => b.textContent.trim())).toEqual(['Confirm for them', 'Cancel']);
        expect(decisions().getByRole('button', { name: 'Confirm for them' })).toHaveAttribute('data-variant', 'default');
        expect(decisions().getByRole('button', { name: 'Cancel' })).toHaveAttribute('data-variant', 'destructive');
      });

      it('confirms it for them with an optional message', async () => {
        const user = userEvent.setup();
        await show(UNCONFIRMED);
        api.decide.mockResolvedValue(request({ status: 'submitted', next: ['approved', 'changes', 'rejected'] }));

        await user.click(decisions().getByRole('button', { name: 'Confirm for them' }));
        expect(screen.getByRole('textbox', { name: 'Message to the requester' })).toHaveAttribute(
          'placeholder',
          'Optional message to the requester',
        );
        await user.type(screen.getByRole('textbox', { name: 'Message to the requester' }), 'Confirmed at the desk.');
        await user.click(screen.getByRole('button', { name: 'Confirm for them and e-mail Alice' }));

        expect(api.decide).toHaveBeenCalledWith('r1', 'submitted', 'Confirmed at the desk.');
        expect(onchange).toHaveBeenCalledOnce();
        await waitFor(() => expect(screen.queryByText(NOTE)).toBeNull());
      });

      it('reads Back to new from any other state', async () => {
        await show({ status: 'changes', next: ['submitted', 'approved'] });

        expect(decisions().getByRole('button', { name: 'Back to new' })).toHaveAttribute('data-variant', 'secondary');
      });
    });

    it('offers nothing to decide for a request with no next step', async () => {
      await show({ status: 'completed', next: [] });

      expect(screen.queryByRole('region', { name: 'Decision' })).toBeNull();
    });
  });

  describe('answers', () => {
    it('lists what the requester answered', async () => {
      await show({
        answers: [
          { id: 'course', label: 'Course', type: 'text', value: 'ME 101', text: 'ME 101' },
          { id: 'why', label: 'What it is for', type: 'textarea', value: 'A shelf', text: 'A shelf' },
        ],
      });

      expect(screen.getByRole('heading', { name: 'Answers' })).toBeInTheDocument();
      expect(screen.getByText('Course')).toBeInTheDocument();
      expect(screen.getByText('ME 101')).toBeInTheDocument();
      expect(screen.getByText('What it is for')).toBeInTheDocument();
    });

    it('leaves the answers out when there are none', async () => {
      await show({ answers: [] });

      expect(screen.queryByRole('heading', { name: 'Answers' })).toBeNull();
    });
  });

  describe('files', () => {
    it('lists each file with its size, settings, materials and description', async () => {
      await show({
        files: [
          file({
            id: 'f1',
            name: 'bracket.stl',
            size: 250 * 1024,
            settings: {
              layer_height: '0.2',
              infill: '20',
              supports: 'none',
              copies: 2,
              materials: ['PLA Orange', 'PETG Blue'],
              description: 'The top one is thinner.',
              own: true,
              answers: [
                { id: 'layer_height', label: 'Layer height', type: 'select', value: '0.2', text: '0.2 mm' },
                { id: 'colour_note', label: 'Colour note', type: 'text', value: 'matte', text: 'matte' },
              ],
            },
          }),
        ],
      });

      const row = screen.getByRole('button', { name: 'Download bracket.stl' }).closest<HTMLElement>('.rounded-card')!;
      expect(within(row).getByText('bracket.stl')).toBeInTheDocument();
      expect(within(row).getByText('250 KB')).toBeInTheDocument();
      expect(screen.getByText('0.2 mm · 20% infill · No supports · ×2')).toBeInTheDocument();
      expect(screen.getByText('own settings')).toBeInTheDocument();
      expect(screen.getByText('The top one is thinner.')).toBeInTheDocument();
      expect(pillTexts(row)).toEqual(['1. PLA Orange', '2. PETG Blue']);
      // Answers to questions of the form's own show; the built-in ones are above.
      expect(screen.getByText('Colour note')).toBeInTheDocument();
      expect(screen.queryByText('Layer height')).toBeNull();
    });

    it('marks a file staff added', async () => {
      await show({ files: [file({ added_by: 'user:staff' }), file({ id: 'f2', name: 'mine.stl', added_by: 'requester' })] });

      expect(screen.getAllByText('added by staff')).toHaveLength(1);
    });

    it.each([
      [{ state: 'pending', at: '' }, 'Slicing…'],
      [{ state: 'unsupported', at: '' }, 'No automatic estimate for this kind of file'],
      [{ state: 'failed', detail: 'non-manifold', at: '' }, 'Slicing failed: non-manifold'],
      [{ state: 'failed', at: '' }, 'Slicing failed'],
      [{ state: 'done', seconds: 3720, grams: 12.4, at: '' }, '1 h 02 m · 12 g'],
    ])('draws a file’s estimate %j as %s', async (estimate, text) => {
      await show({ files: [file({ estimate })] });

      expect(screen.getByText(text)).toBeInTheDocument();
    });

    it('downloads one file', async () => {
      const user = userEvent.setup();
      await show();
      api.download.mockResolvedValue({ url: 'https://files.example.edu/bracket.stl?sig=1' });

      await user.click(screen.getByRole('button', { name: 'Download bracket.stl' }));

      expect(api.download).toHaveBeenCalledWith('r1', 'f1');
      expect(open).toHaveBeenCalledWith('https://files.example.edu/bracket.stl?sig=1', '_blank', 'noopener');
    });

    it('downloads every file as a zip when there are several', async () => {
      const user = userEvent.setup();
      await show({ files: [file(), file({ id: 'f2', name: 'hinge.3mf' })] });
      api.download.mockResolvedValue({ url: 'https://files.example.edu/all.zip' });

      await user.click(screen.getByRole('button', { name: 'All as zip' }));

      expect(api.download).toHaveBeenCalledWith('r1', '');
      expect(open).toHaveBeenCalledWith('https://files.example.edu/all.zip', '_blank', 'noopener');
    });

    it('offers no zip for one file', async () => {
      await show();

      expect(screen.queryByRole('button', { name: 'All as zip' })).toBeNull();
    });

    it('says why a download failed', async () => {
      const user = userEvent.setup();
      await show();
      api.download.mockRejectedValue(new Error('The file is gone.'));

      await user.click(screen.getByRole('button', { name: 'Download bracket.stl' }));

      expect(await screen.findByText('The file is gone.')).toBeInTheDocument();
      expect(open).not.toHaveBeenCalled();
    });

    it('previews the meshes the server can read, once on screen', async () => {
      await show({
        files: [file({ id: 'f1', name: 'bracket.STL' }), file({ id: 'f2', name: 'hinge.3mf' }), file({ id: 'f3', name: 'housing.step' })],
      });

      expect(screen.getAllByLabelText('Reading the model')).toHaveLength(2);
      expect(api.fileMesh).not.toHaveBeenCalled();
      showAll();
      expect(api.fileMesh.mock.calls).toEqual([
        ['r1', 'f1'],
        ['r1', 'f2'],
      ]);
    });
  });

  describe('staff upload', () => {
    const model = new File(['solid gear'], 'gear.stl', { type: 'model/stl' });
    const input = (container: HTMLElement) => container.querySelector<HTMLInputElement>('#attach-r1')!;

    const pick = async (user: ReturnType<typeof userEvent.setup>) => {
      api.request.mockResolvedValue(request());
      const { container } = render(RequestDetail, { props: { id: 'r1', onchange } });
      await settle();
      expect(input(container)).toHaveAttribute('accept', '.stl,.3mf,.obj,.step,.stp,.amf');
      await user.upload(input(container), model);
      return container;
    };

    it('opens the file picker from the Upload a file button', async () => {
      const user = userEvent.setup();
      api.request.mockResolvedValue(request());
      const { container } = render(RequestDetail, { props: { id: 'r1', onchange } });
      await settle();
      const clicked = vi.fn();
      input(container).addEventListener('click', clicked);

      await user.click(screen.getByRole('button', { name: 'Upload a file' }));

      expect(clicked).toHaveBeenCalledOnce();
    });

    it('uploads a picked model with its copies, showing progress', async () => {
      const user = userEvent.setup();
      await pick(user);

      expect(screen.getByText('gear.stl')).toBeInTheDocument();
      expect(screen.getByText(/takes this request's materials and print settings/)).toBeInTheDocument();
      const copies = screen.getByRole('spinbutton', { name: 'Copies' });
      expect(copies).toHaveValue(1);
      await user.clear(copies);
      await user.type(copies, '3');

      let finish: (view: RequestView) => void = () => undefined;
      api.uploadRequestFile.mockImplementation((_id, _file, _copies, onProgress) => {
        onProgress?.(25, 100);
        return new Promise((resolve) => (finish = resolve));
      });
      await user.click(screen.getByRole('button', { name: 'Upload' }));

      expect(api.uploadRequestFile).toHaveBeenCalledWith('r1', model, 3, expect.any(Function));
      const bar = await screen.findByRole('progressbar', { name: 'Upload of gear.stl' });
      expect(bar).toHaveAttribute('aria-valuenow', '25');
      expect(screen.getByRole('button', { name: 'Cancel' })).toBeDisabled();

      finish(request({ files: [file(), file({ id: 'f9', name: 'gear.stl', added_by: 'user:staff' })] }));
      await waitFor(() => expect(screen.queryByRole('progressbar')).toBeNull());
      expect(screen.queryByRole('spinbutton', { name: 'Copies' })).toBeNull();
      expect(screen.getByText('added by staff')).toBeInTheDocument();
      expect(onchange).toHaveBeenCalledOnce();
    });

    it.each([
      ['99', 50],
      ['0', 1],
      ['', 1],
    ])('holds %j copies to %d', async (typed, sent) => {
      const user = userEvent.setup();
      await pick(user);
      api.uploadRequestFile.mockResolvedValue(request());

      const copies = screen.getByRole('spinbutton', { name: 'Copies' });
      await user.clear(copies);
      if (typed) await user.type(copies, typed);
      await user.click(screen.getByRole('button', { name: 'Upload' }));

      expect(api.uploadRequestFile).toHaveBeenCalledWith('r1', model, sent, expect.any(Function));
    });

    it('keeps the file and says why when the upload fails', async () => {
      const user = userEvent.setup();
      await pick(user);
      api.uploadRequestFile.mockRejectedValue({ problem: { detail: 'The file is too large.' } });

      await user.click(screen.getByRole('button', { name: 'Upload' }));

      expect(await screen.findByText('The file is too large.')).toBeInTheDocument();
      expect(screen.getByText('gear.stl')).toBeInTheDocument();
      expect(screen.queryByRole('progressbar')).toBeNull();
    });

    it('lets the picked file go', async () => {
      const user = userEvent.setup();
      await pick(user);

      await user.click(screen.getByRole('button', { name: 'Cancel' }));

      expect(screen.queryByText('gear.stl')).toBeNull();
      expect(api.uploadRequestFile).not.toHaveBeenCalled();
    });
  });

  describe('materials', () => {
    it('shows the request’s materials in order', async () => {
      await show({ options: { materials: ['PETG Blue', 'PLA Orange'] } });

      const section = screen.getByRole('heading', { name: 'Material for parts without their own' }).parentElement!;
      expect(pillTexts(section)).toEqual(['1. PETG Blue', '2. PLA Orange']);
    });

    it('changes the material of every part without its own', async () => {
      const user = userEvent.setup();
      await show({ options: { materials: ['PLA Orange'] } });
      api.editParts.mockResolvedValue(request({ options: { materials: ['PLA Orange', 'PETG Blue'] } }));

      await user.click(screen.getByRole('button', { name: 'Change' }));
      expect(screen.getByRole('heading', { name: 'Material for every part without its own' })).toBeInTheDocument();
      // The current choice comes chosen.
      const chosen = screen.getByRole('list', { name: 'Chosen materials, first choice first' });
      expect(within(chosen).getByRole('button', { name: 'Remove PLA Orange' })).toBeInTheDocument();

      const offered = within(screen.getByRole('group', { name: 'Materials to choose from' }));
      await user.click(offered.getByRole('button', { name: 'PETG Blue, PETG' }));
      await user.click(screen.getByRole('button', { name: 'Save' }));

      expect(api.editParts).toHaveBeenCalledWith('r1', ['PLA Orange', 'PETG Blue'], []);
      await waitFor(() => expect(screen.queryByRole('heading', { name: 'Material for every part without its own' })).toBeNull());
    });

    it('does not pre-select No preference, the * key', async () => {
      const user = userEvent.setup();
      await show({ options: { materials: ['*'] } });

      const section = screen.getByRole('heading', { name: 'Material for parts without their own' }).parentElement!;
      expect(within(section).getByText('No preference')).toBeInTheDocument();

      await user.click(screen.getByRole('button', { name: 'Change' }));

      expect(screen.queryByRole('list', { name: 'Chosen materials, first choice first' })).toBeNull();
      expect(screen.getByText('Press a material for the first choice.')).toBeInTheDocument();
      const offered = within(screen.getByRole('group', { name: 'Materials to choose from' }));
      expect(offered.getByRole('button', { name: 'No preference' })).toHaveAttribute('aria-pressed', 'false');
    });

    it('keeps the other choices but drops No preference when editing', async () => {
      const user = userEvent.setup();
      await show({ options: { materials: ['PETG Blue', '*'] } });
      api.editParts.mockResolvedValue(request());

      await user.click(screen.getByRole('button', { name: 'Change' }));
      await user.click(screen.getByRole('button', { name: 'Save' }));

      expect(api.editParts).toHaveBeenCalledWith('r1', ['PETG Blue'], []);
    });

    it('closes the editor without saving', async () => {
      const user = userEvent.setup();
      await show();

      await user.click(screen.getByRole('button', { name: 'Change' }));
      await user.click(screen.getByRole('button', { name: 'Cancel' }));

      expect(screen.queryByRole('heading', { name: 'Material for every part without its own' })).toBeNull();
      expect(api.editParts).not.toHaveBeenCalled();
    });

    it('stays open and says why when the change is refused', async () => {
      const user = userEvent.setup();
      await show();
      api.editParts.mockRejectedValue(new Error('PLA Orange is out of stock.'));

      await user.click(screen.getByRole('button', { name: 'Change' }));
      await user.click(screen.getByRole('button', { name: 'Save' }));

      expect(await screen.findByText('PLA Orange is out of stock.')).toBeInTheDocument();
      expect(screen.getByRole('heading', { name: 'Material for every part without its own' })).toBeInTheDocument();
    });
  });

  describe('parts', () => {
    const PARTS = [
      part({ id: 'p1', name: 'bracket.stl', copy: 1, status: 'waiting' }),
      part({ id: 'p2', name: 'bracket.stl', copy: 2, status: 'printed', prints: 2, materials: ['PETG Blue'] }),
      part({ id: 'p3', name: 'hinge.stl', status: 'dropped' }),
      part({ id: 'p4', name: 'lid.stl', status: 'review' }),
    ];
    const rows = () => screen.getAllByRole('row').slice(1);

    it('lists each part with its state and how often it printed', async () => {
      await show({ parts: PARTS, printed: 1, total: 4 });

      expect(screen.getByRole('heading', { name: 'Parts · 1 of 4 printed' })).toBeInTheDocument();
      expect(rows().map((r) => within(r).getAllByRole('cell')[0]!.textContent.trim())).toEqual([
        'bracket.stl',
        'bracket.stl #2 · printed 2×',
        'hinge.stl',
        'lid.stl',
      ]);
      expect(rows().map((r) => within(r).getAllByRole('cell')[2]!.textContent.trim())).toEqual(['waiting', 'printed', 'dropped', 'review']);
      expect(rows()[2]).toHaveClass('opacity-50');
    });

    it('drops a waiting part and restores a dropped one', async () => {
      const user = userEvent.setup();
      await show({ parts: PARTS });
      api.editParts.mockResolvedValue(request({ parts: PARTS }));

      await user.click(within(rows()[0]!).getByRole('button', { name: 'Drop' }));
      expect(api.editParts).toHaveBeenLastCalledWith('r1', undefined, [{ id: 'p1', dropped: true }]);

      await user.click(within(rows()[2]!).getByRole('button', { name: 'Restore' }));
      expect(api.editParts).toHaveBeenLastCalledWith('r1', undefined, [{ id: 'p3', dropped: false }]);
      expect(onchange).toHaveBeenCalledTimes(2);

      // A printed or reviewed part is neither dropped nor restored here.
      expect(within(rows()[1]!).queryByRole('button', { name: /Drop|Restore/ })).toBeNull();
      expect(within(rows()[3]!).queryByRole('button', { name: /Drop|Restore/ })).toBeNull();
    });

    it('gives one part a material of its own', async () => {
      const user = userEvent.setup();
      await show({ parts: PARTS });
      api.editParts.mockResolvedValue(request({ parts: PARTS }));

      await user.click(within(rows()[0]!).getByRole('button', { name: 'Own material' }));
      expect(screen.getByRole('heading', { name: 'Material for bracket.stl' })).toBeInTheDocument();
      // A part's own choice starts empty.
      expect(screen.queryByRole('list', { name: 'Chosen materials, first choice first' })).toBeNull();

      await user.click(within(screen.getByRole('group', { name: 'Materials to choose from' })).getByRole('button', { name: 'PETG Blue, PETG' }));
      await user.click(screen.getByRole('button', { name: 'Save' }));

      expect(api.editParts).toHaveBeenCalledWith('r1', undefined, [{ id: 'p1', materials: ['PETG Blue'] }]);
    });

    it('returns a part to its file’s material', async () => {
      const user = userEvent.setup();
      await show({ parts: PARTS });
      api.editParts.mockResolvedValue(request({ parts: PARTS }));

      const own = rows()[1]!;
      expect(within(own).getByText('PETG Blue')).toBeInTheDocument();
      await user.click(within(own).getByRole('button', { name: "Use the file's" }));

      expect(api.editParts).toHaveBeenCalledWith('r1', undefined, [{ id: 'p2', materials: [] }]);
    });
  });

  describe('estimate', () => {
    it('draws the slicer’s estimate and its detail', async () => {
      await show({ estimate: { state: 'done', seconds: 7200, grams: 80, detail: 'With supports.', at: '' } });

      expect(screen.getByText('2 h 00 m · 80 g')).toBeInTheDocument();
      expect(screen.getByText('slicer')).toBeInTheDocument();
      expect(screen.getByText('With supports.')).toBeInTheDocument();
    });

    it('draws a failed estimate without its detail twice', async () => {
      await show({ estimate: { state: 'failed', detail: 'No profile.', at: '' } });

      expect(screen.getByText('Slicing failed: No profile.')).toBeInTheDocument();
      expect(screen.queryByText('No profile.')).toBeNull();
    });

    it('asks the slicer again', async () => {
      const user = userEvent.setup();
      await show();
      api.autoEstimate.mockResolvedValue(request({ estimate: { state: 'pending', at: '' } }));

      await user.click(screen.getByRole('button', { name: 'Estimate by slicing' }));

      expect(api.autoEstimate).toHaveBeenCalledWith('r1');
      expect(await screen.findByText('Slicing…')).toBeInTheDocument();
      expect(screen.getByRole('button', { name: 'Estimate by slicing' })).toBeDisabled();
    });

    it('reads the request again every 4 seconds while an estimate is pending', async () => {
      vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
      await show({ files: [file({ estimate: { state: 'pending', at: '' } })] });
      expect(api.request).toHaveBeenCalledTimes(1);

      api.request.mockResolvedValue(request({ files: [file({ estimate: { state: 'done', seconds: 600, grams: 5, at: '' } })] }));
      vi.advanceTimersByTime(4000);
      expect(api.request).toHaveBeenCalledTimes(2);
      expect(await screen.findByText('10 m · 5 g')).toBeInTheDocument();

      // Nothing pends any more, so nothing more is read.
      vi.advanceTimersByTime(12000);
      expect(api.request).toHaveBeenCalledTimes(2);
    });

    it('reads nothing again when no estimate is pending', async () => {
      vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
      await show();

      vi.advanceTimersByTime(20000);
      expect(api.request).toHaveBeenCalledTimes(1);
    });
  });

  describe('conversation', () => {
    it('lists the timeline newest first, naming who wrote', async () => {
      await show({
        timeline: [
          entry({ who: 'requester', kind: 'comment', text: 'Please print it in orange.' }),
          entry({ who: 'system', kind: 'status', text: '', status: 'approved' }),
          entry({ who: 'user:bob', kind: 'note', text: 'Check the wall thickness.' }),
        ],
      });

      const items = within(screen.getByRole('heading', { name: 'Conversation' }).parentElement!).getAllByRole('listitem');
      expect(items).toHaveLength(3);
      expect(items[0]).toHaveTextContent('bob');
      expect(items[0]).toHaveTextContent('note for staff');
      expect(items[0]).toHaveTextContent('Check the wall thickness.');
      expect(items[1]).toHaveTextContent('System');
      expect(within(items[1]!).getByText('Approved')).toBeInTheDocument();
      expect(items[2]).toHaveTextContent('Alice Example');
      expect(items[2]).toHaveTextContent('Please print it in orange.');
    });

    it('e-mails a comment to the requester by default', async () => {
      const user = userEvent.setup();
      await show();
      api.comment.mockResolvedValue(request({ timeline: [entry({ who: 'user:staff', text: 'On it.' })] }));

      const send = screen.getByRole('button', { name: 'Send' });
      expect(send).toBeDisabled();
      expect(screen.getByRole('checkbox', { name: 'E-mail it to the requester' })).toBeChecked();

      await user.type(screen.getByRole('textbox', { name: 'Comment' }), 'On it.');
      await user.click(send);

      expect(api.comment).toHaveBeenCalledWith('r1', 'On it.', true);
      expect(screen.getByRole('textbox', { name: 'Comment' })).toHaveValue('');
      expect(onchange).toHaveBeenCalledOnce();
    });

    it('saves a note for staff only', async () => {
      const user = userEvent.setup();
      await show();
      api.comment.mockResolvedValue(request());

      await user.click(screen.getByRole('checkbox', { name: 'E-mail it to the requester' }));
      await user.type(screen.getByRole('textbox', { name: 'Comment' }), 'Uses the spare spool.');
      await user.click(screen.getByRole('button', { name: 'Save note' }));

      expect(api.comment).toHaveBeenCalledWith('r1', 'Uses the spare spool.', false);
    });

    it('sends no blank comment', async () => {
      const user = userEvent.setup();
      await show();

      await user.type(screen.getByRole('textbox', { name: 'Comment' }), '   ');

      expect(screen.getByRole('button', { name: 'Send' })).toBeDisabled();
    });

    it('keeps the comment when it cannot be sent', async () => {
      const user = userEvent.setup();
      await show();
      api.comment.mockRejectedValue(new Error('Mail is down.'));

      await user.type(screen.getByRole('textbox', { name: 'Comment' }), 'Hello');
      await user.click(screen.getByRole('button', { name: 'Send' }));

      expect(await screen.findByText('Mail is down.')).toBeInTheDocument();
      expect(screen.getByRole('textbox', { name: 'Comment' })).toHaveValue('Hello');
    });
  });
});
