import { render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import type { Bed, Candidate } from '../lib/types';
import { holdFakeApi, type FakeApi } from '../test/fake-api';
import { bed, bedPart, candidate, choice, part } from '../test/fixtures';
import { resetToasts, toastSpy } from '../test/toast';
import { choose, openSelect, optionLabels, pillTexts, settle } from '../test/ui';
import BedsTab from './beds-tab.svelte';

vi.mock('@prusa/connect-ui/primitives', async (importOriginal) =>
  (await import('../test/toast')).withToastSpy(await importOriginal<object>()),
);

const MATERIALS = [
  choice({ name: 'PLA Orange', type: 'PLA' }),
  choice({ name: 'PLA White', type: 'PLA', color: '#ffffffff' }),
  choice({ name: 'PETG Blue', type: 'PETG', color: '#1050c0ff' }),
];

const column = (name: string) => screen.getByRole('listitem', { name });
const columnNames = () => within(screen.getByRole('list', { name: 'Beds by stage' })).getAllByRole('listitem', { name: /./ }).filter((el) => el.tagName === 'SECTION').map((s) => s.getAttribute('aria-label'));
const bedNames = (inside: HTMLElement) =>
  [...inside.querySelectorAll('[data-slot="card"]')].map((card) => card.querySelector('span.font-medium')?.textContent.trim());

describe('BedsTab', () => {
  let api: FakeApi;
  let open: ReturnType<typeof vi.fn>;

  const show = async (beds: Bed[], waiting: Candidate[] = []) => {
    api.beds.mockResolvedValue({ beds });
    api.candidates.mockResolvedValue({ candidates: waiting });
    const view = render(BedsTab);
    await settle();
    return view;
  };

  beforeEach(() => {
    resetToasts();
    ({ api } = holdFakeApi());
    api.materials.mockResolvedValue({ catalog: { ready: true, choices: MATERIALS }, any_material: '*' });
    open = vi.fn();
    vi.stubGlobal('open', open);
  });

  afterEach(() => {
    Object.defineProperty(document, 'hidden', { configurable: true, value: false });
  });

  describe('columns', () => {
    const ALL = [
      bed({ id: 'b-done', name: 'Done bed', status: 'reviewed' }),
      bed({ id: 'b-review', name: 'Finished bed', status: 'finished', outcome: 'finished' }),
      bed({ id: 'b-print', name: 'Printing bed', status: 'printing', device: 'd1' }),
      bed({ id: 'b-send', name: 'Sending bed', status: 'sending', device: 'd1', created_at: '2026-11-03T00:00:00Z' }),
      bed({ id: 'b-ready', name: 'Sliced bed', status: 'prepared', gcode: { name: 'bed-b-ready.bgcode', size: 1000 } }),
      bed({ id: 'b-noslice', name: 'Unsliced bed', status: 'prepared', created_at: '2026-11-04T00:00:00Z' }),
      bed({ id: 'b-draft', name: 'Draft bed', status: 'draft', created_at: '2026-11-01T00:00:00Z' }),
      bed({ id: 'b-gone', name: 'Archived bed', status: 'archived' }),
    ];

    it('shows the stages in order: Waiting, To be sliced, Ready to print, Printing, To review, Done', async () => {
      await show([]);

      expect(columnNames()).toEqual(['Waiting for a bed', 'To be sliced', 'Ready to print', 'Printing', 'To review', 'Done']);
    });

    it('puts each bed in its stage, oldest first, and leaves archived beds out', async () => {
      await show(ALL);

      expect(bedNames(column('To be sliced'))).toEqual(['Draft bed', 'Unsliced bed']);
      expect(bedNames(column('Ready to print'))).toEqual(['Sliced bed']);
      // Sending comes before printing along the timeline.
      expect(bedNames(column('Printing'))).toEqual(['Sending bed', 'Printing bed']);
      expect(bedNames(column('To review'))).toEqual(['Finished bed']);
      expect(screen.queryByText('Archived bed')).toBeNull();
    });

    it('counts the beds of each stage', async () => {
      await show(ALL);

      const count = (name: string) => column(name).querySelector('h3 [data-slot="badge"]')?.textContent.trim();
      expect(['To be sliced', 'Ready to print', 'Printing', 'To review', 'Done'].map(count)).toEqual(['2', '1', '2', '1', '1']);
    });

    it('names a prepared bed without G-code as one to be sliced', async () => {
      await show([bed({ name: 'Unsliced bed', status: 'prepared' })]);

      expect(within(column('To be sliced')).getByText('To be sliced', { selector: '[data-slot="badge"]' })).toBeInTheDocument();
    });

    it('hides the done beds until asked', async () => {
      const user = userEvent.setup();
      await show(ALL);

      expect(within(column('Done')).queryByText('Done bed')).toBeNull();
      await user.click(within(column('Done')).getByRole('button', { name: 'Show' }));
      expect(within(column('Done')).getByText('Done bed')).toBeInTheDocument();
      expect(within(column('Done')).getByText(/^Reviewed ·/)).toBeInTheDocument();
      await user.click(within(column('Done')).getByRole('button', { name: 'Hide' }));
      expect(within(column('Done')).queryByText('Done bed')).toBeNull();
    });

    it('says so for an empty stage', async () => {
      await show([]);

      expect(within(column('Ready to print')).getByText('No bed ready to print.')).toBeInTheDocument();
      expect(within(column('Printing')).getByText('No bed printing.')).toBeInTheDocument();
      expect(within(column('Done')).queryByRole('button', { name: 'Show' })).toBeNull();
    });

    it('reviews a finished bed in its card', async () => {
      await show([bed({ name: 'Finished bed', status: 'finished', outcome: 'finished' })]);

      const card = column('To review');
      expect(within(card).getByText(/\(finished\)$/)).toBeInTheDocument();
      expect(within(card).getByRole('button', { name: 'All good, save' })).toBeInTheDocument();
    });

    it('shows the G-code’s name, time and weight', async () => {
      await show([bed({ status: 'prepared', gcode: { name: 'bed-b1.bgcode', size: 1, seconds: 4500, grams: 31.7 } })]);

      expect(screen.getByTitle('bed-b1.bgcode').parentElement).toHaveTextContent('bed-b1.bgcode · 1 h 15 m · 32 g');
    });

    it('says what the problem is when the beds cannot be read', async () => {
      api.beds.mockRejectedValue({ problem: { detail: 'Beds are locked.' } });
      render(BedsTab);

      expect(await screen.findByText('Beds are locked.')).toBeInTheDocument();
    });
  });

  describe('waiting for a bed', () => {
    const WAITING = [
      candidate({ request_id: 'r1', label: 'PR-1', title: 'Shelf bracket', part: part({ id: 'p1', name: 'bracket.stl' }), settings: { layer_height: '0.2', copies: 1 } }),
      candidate({ request_id: 'r1', label: 'PR-1', title: 'Shelf bracket', part: part({ id: 'p2', name: 'bracket.stl', copy: 2, prints: 1 }) }),
      candidate({ request_id: 'r2', label: 'PR-2', title: 'Robot arm', requester: 'Bob Example', needed_by: '2099-01-02', part: part({ id: 'p3', name: 'arm.stl' }), choices: ['PETG Blue'] }),
    ];

    it('lists the approved parts by request, the earliest deadline first', async () => {
      await show([], WAITING);

      const waiting = column('Waiting for a bed');
      expect(waiting.querySelector('h3 [data-slot="badge"]')?.textContent.trim()).toBe('3');
      const groups = within(waiting).getAllByRole('button', { name: 'New bed from these' }).map((b) => b.closest('.rounded-card')!);
      expect(groups.map((g) => g.querySelector('.font-mono')?.textContent)).toEqual(['PR-2', 'PR-1']);
      expect(within(groups[0] as HTMLElement).getByText('by 2099-01-02')).toBeInTheDocument();
      expect(within(groups[1] as HTMLElement).getByText('bracket.stl #2')).toBeInTheDocument();
      expect(within(groups[1] as HTMLElement).getByText('0.2 mm')).toBeInTheDocument();
      // A part printed before waits for a reprint.
      expect(within(groups[1] as HTMLElement).getAllByText('reprint')).toHaveLength(1);
      expect(pillTexts(groups[0]!)).toEqual(['PETG Blue']);
    });

    it('says so when nothing waits', async () => {
      await show([]);

      expect(within(column('Waiting for a bed')).getByText('Nothing waits')).toBeInTheDocument();
      expect(within(column('Waiting for a bed')).getByText('Every approved part is on a bed.')).toBeInTheDocument();
    });

    it('shows six requests, and the rest when asked', async () => {
      const user = userEvent.setup();
      const many = Array.from({ length: 8 }, (_, i) =>
        candidate({ request_id: `r${i}`, label: `PR-${i}`, part: part({ id: `p${i}` }) }),
      );
      await show([], many);

      const waiting = column('Waiting for a bed');
      expect(within(waiting).getAllByRole('button', { name: 'New bed from these' })).toHaveLength(6);
      await user.click(within(waiting).getByRole('button', { name: 'Show all 8 requests' }));
      expect(within(waiting).getAllByRole('button', { name: 'New bed from these' })).toHaveLength(8);
      await user.click(within(waiting).getByRole('button', { name: 'Show fewer' }));
      expect(within(waiting).getAllByRole('button', { name: 'New bed from these' })).toHaveLength(6);
    });

    it('starts a bed from one request’s parts', async () => {
      const user = userEvent.setup();
      await show([], WAITING);
      api.candidates.mockResolvedValue({ candidates: WAITING });
      api.saveBed.mockResolvedValue(bed());

      const group = within(column('Waiting for a bed')).getAllByRole('button', { name: 'New bed from these' })[1]!;
      await user.click(group);

      expect(await screen.findByText('New bed')).toBeInTheDocument();
      await user.click(screen.getByRole('button', { name: 'Save bed with 2 parts' }));
      expect(api.saveBed).toHaveBeenCalledWith('', {
        name: '',
        material: '',
        note: '',
        parts: [
          { request_id: 'r1', part_id: 'p1' },
          { request_id: 'r1', part_id: 'p2' },
        ],
      });
    });
  });

  describe('what to slice', () => {
    const toggle = () => screen.getByRole('button', { name: /What to slice/ });

    it('groups a draft bed’s parts by material and settings, open at first', async () => {
      await show([
        bed({
          material: 'PLA Orange',
          parts: [
            bedPart({ part_id: 'p1', name: 'a.stl', choices: ['PLA Orange', 'PETG Blue'], settings: { layer_height: '0.2', infill: '15', copies: 1 } }),
            bedPart({
              part_id: 'p2',
              name: 'b.stl',
              copy: 2,
              choices: ['PLA Orange', 'PETG Blue'],
              settings: { layer_height: '0.2', infill: '15', copies: 4 },
              needed_by: '2099-02-01',
              description: 'The handle side up.',
              notes: 'For the open day.',
              answers: [{ id: 'finish', label: 'Finish', type: 'text', value: 'matte', text: 'matte' }],
            }),
            bedPart({ part_id: 'p3', name: 'c.stl', label: 'PR-2', requester: 'Bob Example', choices: ['PLA White'] }),
          ],
        }),
      ]);

      expect(toggle()).toHaveAttribute('aria-expanded', 'true');
      const box = toggle().parentElement!;
      expect(within(box).getByText('Bed material')).toBeInTheDocument();
      const groups = [...box.querySelectorAll(':scope > div.border-t')];
      expect(groups).toHaveLength(2);
      // The two first choices are both PLA, which is worth a look.
      expect(within(box).getByText('Different first-choice materials: PLA Orange, PLA White')).toBeInTheDocument();
      expect(within(groups[0] as HTMLElement).getByText('2 parts')).toBeInTheDocument();
      expect(within(groups[0] as HTMLElement).getByText('else PETG Blue')).toBeInTheDocument();
      expect(within(groups[0] as HTMLElement).getByText('· 0.2 mm · 15% infill')).toBeInTheDocument();
      expect(within(groups[0] as HTMLElement).getByText('b.stl #2')).toBeInTheDocument();
      expect(within(groups[0] as HTMLElement).getByText('by 2099-02-01')).toBeInTheDocument();
      expect(within(groups[0] as HTMLElement).getByText('“The handle side up.”')).toBeInTheDocument();
      expect(within(groups[0] as HTMLElement).getByText('Request: For the open day.')).toBeInTheDocument();
      expect(within(groups[0] as HTMLElement).getByText('Finish: matte')).toBeInTheDocument();
      expect(within(groups[1] as HTMLElement).getByText('1 part')).toBeInTheDocument();
      expect(within(groups[1] as HTMLElement).getByText('Bob Example')).toBeInTheDocument();
    });

    it('folds and opens', async () => {
      const user = userEvent.setup();
      await show([bed()]);

      await user.click(toggle());
      expect(toggle()).toHaveAttribute('aria-expanded', 'false');
      expect(screen.queryByText('1 part')).toBeNull();
      await user.click(toggle());
      expect(toggle()).toHaveAttribute('aria-expanded', 'true');
    });

    it('starts folded on a sliced bed', async () => {
      await show([bed({ status: 'prepared', gcode: { name: 'bed-b1.bgcode', size: 1 } })]);

      expect(toggle()).toHaveAttribute('aria-expanded', 'false');
    });

    it('is not offered once a bed prints', async () => {
      await show([bed({ status: 'printing' })]);

      expect(screen.queryByRole('button', { name: /What to slice/ })).toBeNull();
    });

    it('warns of different layer heights, material types and supports', async () => {
      await show([
        bed({
          parts: [
            bedPart({ part_id: 'p1', choices: ['PLA Orange'], settings: { layer_height: '0.2', supports: 'none', copies: 1 } }),
            bedPart({ part_id: 'p2', choices: ['PETG Blue'], settings: { layer_height: '0.15', supports: 'everywhere', copies: 1 } }),
          ],
        }),
      ]);

      expect(within(toggle()).getByText('3 to check')).toBeInTheDocument();
      expect(screen.getByText('Different layer heights: 0.2, 0.15 mm')).toBeInTheDocument();
      expect(screen.getByText('Different material types: PLA, PETG')).toBeInTheDocument();
      expect(screen.getByText('Supports on some parts only')).toBeInTheDocument();
    });

    it('warns of different first choices of one type, leaving No preference out', async () => {
      await show([
        bed({
          parts: [
            bedPart({ part_id: 'p1', choices: ['PLA Orange'] }),
            bedPart({ part_id: 'p2', choices: ['PLA White'] }),
            bedPart({ part_id: 'p3', choices: ['*'] }),
          ],
        }),
      ]);

      expect(screen.getByText('Different first-choice materials: PLA Orange, PLA White')).toBeInTheDocument();
      expect(screen.queryByText(/Different material types/)).toBeNull();
    });

    it('raises nothing for parts that agree', async () => {
      await show([bed({ parts: [bedPart({ part_id: 'p1' }), bedPart({ part_id: 'p2' })] })]);

      expect(within(toggle()).queryByText(/to check/)).toBeNull();
    });
  });

  describe('checks and stale parts', () => {
    it('lists what the G-code and project do not agree on', async () => {
      await show([
        bed({
          status: 'prepared',
          model: 'MK4S',
          gcode: { name: 'bed-b1.bgcode', size: 1 },
          checks: [
            { level: 'warning', source: 'gcode', text: 'Sliced with 0.4 mm nozzle, the parts ask for 0.6.' },
            { level: 'warning', source: 'project', text: 'bracket.stl is missing.' },
            { level: 'info', source: 'gcode', text: 'Two objects carry no label.' },
          ],
        }),
      ]);

      expect(screen.getByText('Sliced for MK4S')).toBeInTheDocument();
      expect(screen.getByText('2 to check')).toBeInTheDocument();
      expect(screen.getByText('Check before printing')).toBeInTheDocument();
      expect(screen.getByText('G-code: Sliced with 0.4 mm nozzle, the parts ask for 0.6.')).toBeInTheDocument();
      expect(screen.getByText('Project: bracket.stl is missing.')).toBeInTheDocument();
      expect(screen.getByText('G-code: Two objects carry no label.')).toHaveClass('text-muted-foreground');
    });

    it('keeps the checks to itself once the bed prints', async () => {
      await show([bed({ status: 'printing', checks: [{ level: 'warning', source: 'gcode', text: 'Odd nozzle.' }] })]);

      expect(screen.queryByText('Check before printing')).toBeNull();
      expect(screen.getByText('1 to check')).toBeInTheDocument();
    });

    it('marks a part the G-code names no object for', async () => {
      await show([
        bed({
          status: 'prepared',
          gcode: { name: 'bed-b1.bgcode', size: 1 },
          parts: [bedPart({ part_id: 'p1', object: 'bracket' }), bedPart({ part_id: 'p2', name: 'hinge.stl' })],
        }),
      ]);

      const marks = screen.getAllByLabelText('no object matched');
      expect(marks).toHaveLength(1);
      expect(marks[0]!.closest('li')).toHaveAttribute('title', expect.stringContaining('no object matched in the G-code'));
      expect(screen.getAllByTitle(/object bracket/)).toHaveLength(1);
    });

    it.each([
      [{ request_status: 'ready' }, 'Its request is already ready for pickup.'],
      [{ request_status: 'canceled' }, 'Its request was canceled.'],
      [{ status: 'printed' }, 'This part is already printed.'],
      [{ status: 'dropped' }, 'This part was dropped from its request.'],
    ])('marks a part that may not need printing: %j', async (over, text) => {
      await show([bed({ parts: [bedPart(over)] })]);

      const icon = screen.getByLabelText(text);
      expect(icon.querySelector('title')?.textContent).toBe(`${text} Check before printing it.`);
    });

    it('marks no stale part on a bed that ended', async () => {
      await show([bed({ status: 'finished', parts: [bedPart({ request_status: 'ready' })] })]);

      expect(screen.queryByLabelText('Its request is already ready for pickup.')).toBeNull();
    });
  });

  describe('the PrusaSlicer project', () => {
    it('writes a project from the parts and opens it', async () => {
      const user = userEvent.setup();
      await show([bed()]);
      api.bedProject.mockResolvedValue({
        url: 'https://files.example.edu/bed-b1.3mf',
        project: { name: 'bed-b1.3mf', size: 1, generated: true, by: 'system', at: '', skipped: ['huge.stl:too big'] },
      });

      expect(screen.getByText('No PrusaSlicer project yet')).toBeInTheDocument();
      await user.click(screen.getByRole('button', { name: 'Open in PrusaSlicer' }));

      expect(api.bedProject).toHaveBeenCalledWith('b1', false);
      expect(open).toHaveBeenCalledWith('https://files.example.edu/bed-b1.3mf', '_blank', 'noopener');
      expect(toastSpy.warning).toHaveBeenCalledWith('1 part(s) left out of the project. Add them in PrusaSlicer.');
      expect(api.beds).toHaveBeenCalledTimes(2);
    });

    it('downloads a written project again', async () => {
      const user = userEvent.setup();
      await show([
        bed({
          project: { name: 'bed-b1.3mf', size: 2 << 20, generated: true, by: 'system', at: '2026-11-02T09:30:00Z', skipped: ['huge.stl:too big'], outside: ['wide.stl'] },
        }),
      ]);
      api.projectLink.mockResolvedValue({ url: 'https://files.example.edu/p.3mf' });

      expect(screen.getByText('bed-b1.3mf')).toBeInTheDocument();
      expect(screen.getByText(/2\.0 MB · written by the server/)).toBeInTheDocument();
      expect(screen.getByText('Left out, add by hand: huge.stl')).toBeInTheDocument();
      expect(screen.getByText('Too much for one bed; beside it: wide.stl')).toBeInTheDocument();
      await user.click(screen.getByRole('button', { name: 'Download again' }));

      expect(api.projectLink).toHaveBeenCalledWith('b1');
      expect(open).toHaveBeenCalledWith('https://files.example.edu/p.3mf', '_blank', 'noopener');
    });

    it('writes a new project over the one staff saved', async () => {
      const user = userEvent.setup();
      await show([bed({ project: { name: 'mine.3mf', size: 1, generated: false, by: 'user:dana', at: '' } })]);
      api.bedProject.mockResolvedValue({ url: 'u', project: { name: 'bed-b1.3mf', size: 1, generated: true, by: '', at: '' } });

      expect(screen.getByText(/saved by dana/)).toBeInTheDocument();
      await user.click(screen.getByRole('button', { name: 'New project from the parts' }));

      expect(api.bedProject).toHaveBeenCalledWith('b1', true);
      expect(toastSpy.warning).not.toHaveBeenCalled();
    });

    it('says why the project cannot be written', async () => {
      const user = userEvent.setup();
      await show([bed()]);
      api.bedProject.mockRejectedValue(new Error('No parts to lay out.'));

      await user.click(screen.getByRole('button', { name: 'Open in PrusaSlicer' }));

      expect(await screen.findByText('No parts to lay out.')).toBeInTheDocument();
      expect(open).not.toHaveBeenCalled();
    });
  });

  describe('building a bed', () => {
    const WAITING = [
      candidate({ request_id: 'r1', label: 'PR-1', part: part({ id: 'p1', name: 'bracket.stl' }), choices: ['PLA Orange', 'PETG Blue'], settings: { layer_height: '0.2', copies: 1 }, options: { materials: [], notes: 'Matte if you can.' } }),
      candidate({ request_id: 'r1', label: 'PR-1', part: part({ id: 'p2', name: 'hinge.stl' }), choices: ['PLA Orange'], settings: { layer_height: '0.15', copies: 1 }, options: { materials: [] } }),
      candidate({ request_id: 'r2', label: 'PR-2', title: 'Robot arm', requester: 'Bob Example', needed_by: '2099-03-01', part: part({ id: 'p3', name: 'arm.stl' }), choices: ['PETG Blue'] }),
      candidate({ request_id: 'r3', label: 'PR-3', part: part({ id: 'p4', name: 'any.stl' }), choices: ['*'] }),
    ];

    const start = async () => {
      const user = userEvent.setup();
      const view = await show([], WAITING);
      // The page's New bed button, on the tab line, calls this.
      view.component.newBed();
      await settle();
      return user;
    };

    it('offers every waiting part, by request, with nothing picked', async () => {
      await start();

      expect(screen.getByText('Each part shows the layer height, infill and supports its requester asked for.')).toBeInTheDocument();
      expect(api.candidates).toHaveBeenLastCalledWith('');
      expect(screen.getAllByRole('button', { name: 'Pick all' })).toHaveLength(3);
      expect(screen.getByText('Matte if you can.')).toBeInTheDocument();
      expect(screen.getAllByRole('checkbox').every((c) => c.getAttribute('aria-checked') === 'false')).toBe(true);
      expect(screen.getByRole('button', { name: 'Save bed with 0 parts' })).toBeDisabled();
      // The columns make way while a bed is built.
      expect(screen.queryByRole('list', { name: 'Beds by stage' })).toBeNull();
    });

    it('offers the materials the waiting parts ask for, the most asked first', async () => {
      const user = await start();

      await openSelect(user, 'Material of the bed');
      expect(optionLabels()).toEqual([
        'Any (show every waiting part)',
        'PETG Blue · PETG (2 parts)',
        'PLA Orange · PLA (2 parts)',
      ]);
    });

    it('narrows the parts to a material and marks the backups', async () => {
      const user = await start();
      api.candidates.mockResolvedValue({
        candidates: [
          { ...WAITING[0]!, first: false },
          { ...WAITING[2]!, first: true },
        ],
      });

      await choose(user, 'Material of the bed', 'PETG Blue · PETG (2 parts)');

      expect(api.candidates).toHaveBeenLastCalledWith('PETG Blue');
      await waitFor(() => expect(screen.getAllByRole('checkbox')).toHaveLength(2));
      expect(screen.getAllByText('backup material')).toHaveLength(1);
    });

    it('says so when no part waits for the material', async () => {
      const user = await start();
      api.candidates.mockResolvedValue({ candidates: [] });

      await choose(user, 'Material of the bed', 'PLA Orange · PLA (2 parts)');

      expect(await screen.findByText('No approved part waits for PLA Orange.')).toBeInTheDocument();
    });

    it('picks parts one by one or a request at a time, and saves the bed', async () => {
      const user = await start();
      api.saveBed.mockResolvedValue(bed());

      await user.click(screen.getAllByRole('button', { name: 'Pick all' })[0]!);
      expect(screen.getByRole('button', { name: 'Save bed with 2 parts' })).toBeEnabled();
      await user.click(screen.getByRole('checkbox', { name: /arm\.stl/ }));
      await user.type(screen.getByRole('textbox', { name: 'Note' }), 'Brim on');
      await user.click(screen.getByRole('button', { name: 'Save bed with 3 parts' }));

      expect(api.saveBed).toHaveBeenCalledWith('', {
        name: '',
        material: '',
        note: 'Brim on',
        parts: [
          { request_id: 'r1', part_id: 'p1' },
          { request_id: 'r1', part_id: 'p2' },
          { request_id: 'r2', part_id: 'p3' },
        ],
      });
      await waitFor(() => expect(screen.getByRole('list', { name: 'Beds by stage' })).toBeInTheDocument());
    });

    it('warns when the picked parts asked for different settings', async () => {
      const user = await start();

      await user.click(screen.getByRole('checkbox', { name: /bracket\.stl/ }));
      expect(screen.queryByText(/asked for different settings/)).toBeNull();
      await user.click(screen.getByRole('checkbox', { name: /hinge\.stl/ }));
      expect(
        screen.getByText('The picked parts asked for different settings. Slice them with per-object settings, or split the bed.'),
      ).toBeInTheDocument();
    });

    it('says why a bed cannot be saved', async () => {
      const user = await start();
      api.saveBed.mockRejectedValue({ problem: { detail: 'hinge.stl is on another bed.' } });

      await user.click(screen.getByRole('checkbox', { name: /hinge\.stl/ }));
      await user.click(screen.getByRole('button', { name: 'Save bed with 1 part' }));

      expect(await screen.findByText('hinge.stl is on another bed.')).toBeInTheDocument();
      expect(screen.getByRole('button', { name: 'Save bed with 1 part' })).toBeInTheDocument();
    });

    it('goes back without saving', async () => {
      const user = await start();

      await user.click(screen.getByRole('button', { name: 'Cancel' }));

      expect(screen.getByRole('list', { name: 'Beds by stage' })).toBeInTheDocument();
      expect(api.saveBed).not.toHaveBeenCalled();
    });

    it('changes the parts of a bed, keeping those it holds', async () => {
      const user = userEvent.setup();
      await show([bed({ id: 'b7', name: 'Bed 7', material: 'PLA Orange', note: 'Glue stick', parts: [bedPart({ part_id: 'p9', name: 'held.stl' })] })], WAITING);
      api.candidates.mockResolvedValue({ candidates: [WAITING[1]!] });
      api.saveBed.mockResolvedValue(bed());

      await user.click(screen.getByRole('button', { name: 'Change parts' }));
      await settle();

      expect(screen.getByText('Change bed')).toBeInTheDocument();
      expect(api.candidates).toHaveBeenLastCalledWith('PLA Orange');
      expect(screen.getByRole('textbox', { name: 'Note' })).toHaveValue('Glue stick');
      expect(screen.getByRole('checkbox', { name: /held\.stl/ })).toHaveAttribute('aria-checked', 'true');
      await user.click(screen.getByRole('checkbox', { name: /hinge\.stl/ }));
      await user.click(screen.getByRole('button', { name: 'Save bed with 2 parts' }));

      expect(api.saveBed).toHaveBeenCalledWith('b7', {
        name: 'Bed 7',
        material: 'PLA Orange',
        note: 'Glue stick',
        parts: [
          { request_id: 'r1', part_id: 'p9' },
          { request_id: 'r1', part_id: 'p2' },
        ],
      });
    });
  });

  describe('refreshing', () => {
    it('reads the beds every 15 seconds, and every 5 while one prints', async () => {
      vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
      await show([bed()]);
      expect(api.beds).toHaveBeenCalledTimes(1);

      vi.advanceTimersByTime(10000);
      expect(api.beds).toHaveBeenCalledTimes(1);
      api.beds.mockResolvedValue({ beds: [bed({ status: 'printing' })] });
      vi.advanceTimersByTime(5000);
      expect(api.beds).toHaveBeenCalledTimes(2);
      await settle();

      vi.advanceTimersByTime(5000);
      expect(api.beds).toHaveBeenCalledTimes(3);
    });

    it('reads nothing while the page is hidden', async () => {
      vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
      await show([bed({ status: 'printing' })]);

      Object.defineProperty(document, 'hidden', { configurable: true, value: true });
      vi.advanceTimersByTime(30000);
      expect(api.beds).toHaveBeenCalledTimes(1);
    });
  });
});
