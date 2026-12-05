import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import type { Device } from '@prusa/connect-ui/domain';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { Bed } from '../lib/types';
import { holdFakeApi, ORIGIN, type FakeApi } from '../test/fake-api';
import { bed, bedPart, device } from '../test/fixtures';
import { resetToasts, toastSpy } from '../test/toast';
import { settle } from '../test/ui';
import BedsTab from './beds-tab.svelte';

vi.mock('@prusa/connect-ui/primitives', async (importOriginal) =>
  (await import('../test/toast')).withToastSpy(await importOriginal<object>()),
);

const SLICED = bed({ id: 'b1', name: 'Bed 1', status: 'prepared', material: 'PLA Orange', model: 'MK4S', gcode: { name: 'bed-b1.bgcode', size: 1 } });

const confirmDialog = () => screen.getByRole('alertdialog');

describe('BedsTab actions', () => {
  let api: FakeApi;

  const show = async (beds: Bed[], devices: Device[] = []) => {
    ({ api } = holdFakeApi({ devices }));
    api.beds.mockResolvedValue({ beds });
    const view = render(BedsTab);
    await settle();
    return view;
  };

  beforeEach(() => {
    resetToasts();
  });

  describe('sending to a printer', () => {
    const FLEET = [
      device({ id: 'd-busy', name: 'Busy one', model: 'MK4S', state: { '/state': 'PRINTING' } }),
      device({ id: 'd-xl', name: 'Big one', model: 'XL', state: { '/state': 'IDLE' } }),
      device({ id: 'd-mk4s', name: 'Match one', model: 'MK4S', state: { '/state': 'READY' } }),
      device({ id: 'd-off', name: 'Away one', model: 'MK4S', connected: false }),
      device({ id: 'd-old', name: 'Retired one', model: 'MK4S', retired: { at: '', reason: '' } } as Partial<Device>),
    ];

    it('lists the printers, free and fitting ones first', async () => {
      const user = userEvent.setup();
      await show([SLICED, bed({ id: 'b2', name: 'Bed 2', status: 'printing', device: 'd-busy' })], FLEET);

      await user.click(screen.getByRole('button', { name: 'Send to printer' }));

      const panel = screen.getByText('Send Bed 1 to').closest<HTMLElement>('.rounded-input')!;
      const rows = within(panel).getAllByRole('listitem');
      expect(rows.map((r) => r.querySelector('.font-medium')?.textContent)).toEqual(['Match one', 'Big one', 'Away one', 'Busy one']);
      expect(within(rows[0]!).getByText('Sliced for this printer')).toBeInTheDocument();
      expect(within(rows[0]!).getByText('READY')).toBeInTheDocument();
      expect(within(rows[1]!).getByText('Sliced for MK4S')).toBeInTheDocument();
      expect(within(rows[2]!).getByText('OFFLINE')).toBeInTheDocument();
      expect(within(rows[3]!).getByText('Busy with Bed 2')).toBeInTheDocument();
      expect(within(rows[0]!).getByRole('button', { name: 'Start' })).toBeEnabled();
      expect(within(rows[2]!).getByRole('button', { name: 'Start' })).toBeDisabled();
      expect(within(rows[3]!).getByRole('button', { name: 'Start' })).toBeDisabled();
      expect(screen.queryByText('Retired one')).toBeNull();
    });

    it('starts the bed on a printer it was sliced for', async () => {
      const user = userEvent.setup();
      await show([SLICED], FLEET);
      api.startBed.mockResolvedValue(bed({ status: 'sending' }));

      await user.click(screen.getByRole('button', { name: 'Send to printer' }));
      const row = screen.getByText('Match one').closest('li')!;
      await user.click(within(row).getByRole('button', { name: 'Start' }));

      expect(within(confirmDialog()).getByText('Start Bed 1 on Match one?')).toBeInTheDocument();
      expect(within(confirmDialog()).getByText('Make sure the plate is clear and PLA Orange is loaded.')).toBeInTheDocument();
      const start = within(confirmDialog()).getByRole('button', { name: 'Start' });
      expect(start).toHaveAttribute('data-variant', 'default');
      await user.click(start);

      expect(api.startBed).toHaveBeenCalledWith('b1', 'd-mk4s', false);
      await waitFor(() => expect(api.beds).toHaveBeenCalledTimes(2));
      expect(screen.queryByText('Send Bed 1 to')).toBeNull();
    });

    it('warns before starting on another model or with things to check', async () => {
      const user = userEvent.setup();
      await show([{ ...SLICED, material: undefined, checks: [{ level: 'warning', source: 'gcode', text: 'Nozzle is 0.6 mm.' }] }], FLEET);

      await user.click(screen.getByRole('button', { name: 'Send to printer' }));
      await user.click(within(screen.getByText('Big one').closest('li')!).getByRole('button', { name: 'Start' }));

      expect(
        within(confirmDialog()).getByText(
          'It was sliced for MK4S, and this printer is XL. Check before printing: Nozzle is 0.6 mm. Make sure the plate is clear and the right material is loaded.',
        ),
      ).toBeInTheDocument();
      expect(within(confirmDialog()).getByRole('button', { name: 'Start' })).toHaveAttribute('data-variant', 'destructive');
    });

    it('tells the server the person accepted another model, which it refuses otherwise', async () => {
      const user = userEvent.setup();
      await show([SLICED], FLEET);
      api.startBed.mockResolvedValue(bed({ status: 'sending' }));

      await user.click(screen.getByRole('button', { name: 'Send to printer' }));
      await user.click(within(screen.getByText('Big one').closest('li')!).getByRole('button', { name: 'Start' }));
      await user.click(within(confirmDialog()).getByRole('button', { name: 'Start' }));

      expect(api.startBed).toHaveBeenCalledWith('b1', expect.any(String), true);
    });

    it('starts nothing when the person cancels', async () => {
      const user = userEvent.setup();
      await show([SLICED], FLEET);

      await user.click(screen.getByRole('button', { name: 'Send to printer' }));
      await user.click(within(screen.getByText('Match one').closest('li')!).getByRole('button', { name: 'Start' }));
      await user.click(within(confirmDialog()).getByRole('button', { name: 'Cancel' }));

      expect(api.startBed).not.toHaveBeenCalled();
    });

    it('says why the printer refused', async () => {
      const user = userEvent.setup();
      await show([SLICED], FLEET);
      api.startBed.mockRejectedValue({ problem: { detail: 'The printer is busy.' } });

      await user.click(screen.getByRole('button', { name: 'Send to printer' }));
      await user.click(within(screen.getByText('Match one').closest('li')!).getByRole('button', { name: 'Start' }));
      await user.click(within(confirmDialog()).getByRole('button', { name: 'Start' }));

      expect(await screen.findByText('The printer is busy.')).toBeInTheDocument();
    });

    it('says so when the server has no printers, and closes', async () => {
      const user = userEvent.setup();
      await show([SLICED]);

      await user.click(screen.getByRole('button', { name: 'Send to printer' }));
      expect(screen.getByText('This server has no printers.')).toBeInTheDocument();
      await user.click(screen.getByRole('button', { name: 'Close' }));
      expect(screen.queryByText('Send Bed 1 to')).toBeNull();
    });

    it('offers no sending before the bed is sliced', async () => {
      await show([bed({ status: 'draft' }), bed({ id: 'b2', status: 'prepared' })]);

      expect(screen.queryByRole('button', { name: 'Send to printer' })).toBeNull();
      expect(screen.getAllByRole('button', { name: 'Upload G-code and project' })).toHaveLength(2);
    });
  });

  describe('uploading G-code and the project', () => {
    const card = () => screen.getByText('Bed 1', { selector: 'span.font-medium' }).closest('li')!;
    const drop = (target: Element, files: File[]) => fireEvent.drop(target, { dataTransfer: { files, types: ['Files'] } });
    const gcode = new File(['G1'], 'bed-b1.bgcode');
    const project = new File(['PK'], 'bed-b1.3mf');
    // A bed whose part the G-code names, so an upload saves without a warning.
    const MATCHED = bed({ name: 'Bed 1', parts: [bedPart({ object: 'bracket' })] });

    it('uploads a dropped G-code named after the bed', async () => {
      await show([MATCHED]);
      api.uploadGcode.mockResolvedValue(bed());

      await drop(card(), [gcode]);

      await waitFor(() => expect(toastSpy.success).toHaveBeenCalledWith('G-code of Bed 1 saved.'));
      expect(api.uploadGcode).toHaveBeenCalledWith('b1', gcode, expect.any(Function));
      expect(api.uploadProject).not.toHaveBeenCalled();
    });

    it('uploads the project first when both are dropped together', async () => {
      await show([MATCHED]);
      const order: string[] = [];
      api.uploadProject.mockImplementation(async () => {
        order.push('project');
        return bed();
      });
      api.uploadGcode.mockImplementation(async () => {
        order.push('gcode');
        return bed();
      });

      await drop(card(), [gcode, project]);

      await waitFor(() => expect(toastSpy.success).toHaveBeenCalledWith('project and G-code of Bed 1 saved.'));
      expect(order).toEqual(['project', 'gcode']);
    });

    it.each(['bed-b1.gcode', 'bed-b1 copy.gco', 'bed-b1_v2.g', 'bed-b1.BGCODE'])('takes %s as G-code', async (name) => {
      await show([bed({ name: 'Bed 1' })]);
      api.uploadGcode.mockResolvedValue(bed());

      await drop(card(), [new File(['G1'], name)]);

      await waitFor(() => expect(api.uploadGcode).toHaveBeenCalled());
    });

    it('matches the bed’s name to the letter', async () => {
      await show([bed({ name: 'Bed 1' })]);

      await drop(card(), [new File(['G1'], 'BED-B1.gcode')]);

      expect(within(confirmDialog()).getByText('BED-B1.gcode does not name a bed. This bed is bed-b1.')).toBeInTheDocument();
    });

    it('refuses a file that is neither G-code nor a project', async () => {
      await show([bed({ name: 'Bed 1' })]);

      await drop(card(), [gcode, new File(['x'], 'notes.txt'), new File(['x'], 'part.stl')]);

      expect(toastSpy.error).toHaveBeenCalledWith('notes.txt, part.stl: neither G-code nor a .3mf project.');
      expect(api.uploadGcode).not.toHaveBeenCalled();
    });

    it('refuses two G-codes or two projects', async () => {
      await show([bed({ name: 'Bed 1' })]);

      await drop(card(), [gcode, new File(['G1'], 'bed-b1-b.gcode')]);
      await drop(card(), [project, new File(['PK'], 'bed-b1-b.3mf')]);

      expect(toastSpy.error).toHaveBeenCalledTimes(2);
      expect(toastSpy.error).toHaveBeenCalledWith('Upload one G-code and one project at most.');
      expect(api.uploadGcode).not.toHaveBeenCalled();
      expect(api.uploadProject).not.toHaveBeenCalled();
    });

    it('asks before uploading a file that does not name the bed', async () => {
      const user = userEvent.setup();
      await show([bed({ name: 'Bed 1' })]);
      api.uploadGcode.mockResolvedValue(bed());

      await drop(card(), [new File(['G1'], 'model.gcode')]);

      expect(within(confirmDialog()).getByText('Upload this file to Bed 1?')).toBeInTheDocument();
      expect(within(confirmDialog()).getByText('model.gcode does not name a bed. This bed is bed-b1.')).toBeInTheDocument();
      expect(api.uploadGcode).not.toHaveBeenCalled();

      await user.click(within(confirmDialog()).getByRole('button', { name: 'Upload anyway' }));
      await waitFor(() => expect(api.uploadGcode).toHaveBeenCalledOnce());
    });

    it('names the other bed a file looks like, for both files at once', async () => {
      const user = userEvent.setup();
      await show([bed({ name: 'Bed 1' })]);

      await drop(card(), [new File(['G1'], 'bed-b2_PLA.bgcode'), new File(['PK'], 'shelf.3mf')]);

      expect(within(confirmDialog()).getByText('Upload these files to Bed 1?')).toBeInTheDocument();
      expect(
        within(confirmDialog()).getByText(
          'shelf.3mf does not name a bed. bed-b2_PLA.bgcode looks like the file of another bed (bed-b2). This bed is bed-b1.',
        ),
      ).toBeInTheDocument();
      await user.click(within(confirmDialog()).getByRole('button', { name: 'Cancel' }));
      expect(api.uploadGcode).not.toHaveBeenCalled();
      expect(api.uploadProject).not.toHaveBeenCalled();
    });

    it('names the parts the G-code holds no object for', async () => {
      await show([bed({ name: 'Bed 1' })]);
      api.uploadGcode.mockResolvedValue(bed());
      api.beds.mockResolvedValue({
        beds: [
          bed({
            name: 'Bed 1',
            parts: [
              bedPart({ part_id: 'p1', object: 'bracket' }),
              bedPart({ part_id: 'p2', label: 'PR-2', name: 'hinge.stl', copy: 2 }),
              bedPart({ part_id: 'p3', result: 'dropped' }),
            ],
          }),
        ],
      });

      await drop(card(), [gcode]);

      await waitFor(() =>
        expect(toastSpy.warning).toHaveBeenCalledWith('G-code of Bed 1 saved. 1 part match no object: PR-2 hinge.stl #2'),
      );
    });

    it('counts what the uploads raised to check', async () => {
      await show([bed({ name: 'Bed 1' })]);
      api.uploadProject.mockResolvedValue(bed());
      api.beds.mockResolvedValue({
        beds: [
          bed({
            name: 'Bed 1',
            checks: [
              { level: 'warning', source: 'project', text: 'a' },
              { level: 'warning', source: 'project', text: 'b' },
              { level: 'info', source: 'project', text: 'c' },
            ],
          }),
        ],
      });

      // A project alone matches no objects, so only the checks count.
      await drop(card(), [project]);

      await waitFor(() =>
        expect(toastSpy.warning).toHaveBeenCalledWith('project of Bed 1 saved, with 2 things to check before printing.'),
      );
    });

    it('shows the upload’s progress, then lets it go', async () => {
      await show([bed({ name: 'Bed 1' })]);
      let finish: (b: Bed) => void = () => undefined;
      api.uploadGcode.mockImplementation((_id, _file, onProgress) => {
        onProgress?.(1, 4);
        return new Promise((resolve) => (finish = resolve));
      });

      await drop(card(), [gcode]);

      expect(await screen.findByText('Uploading bed-b1.bgcode…')).toBeInTheDocument();
      expect(screen.getByRole('progressbar', { name: 'Upload of bed-b1.bgcode' })).toHaveAttribute('aria-valuenow', '25');
      finish(bed());
      await waitFor(() => expect(screen.queryByRole('progressbar')).toBeNull());
    });

    it('says why an upload failed', async () => {
      await show([bed({ name: 'Bed 1' })]);
      api.uploadGcode.mockRejectedValue({ problem: { detail: 'The G-code is for another printer.' } });

      await drop(card(), [gcode]);

      expect(await screen.findByText('The G-code is for another printer.')).toBeInTheDocument();
      expect(screen.queryByRole('progressbar')).toBeNull();
      expect(toastSpy.success).not.toHaveBeenCalled();
    });

    it('shows where to drop while a file is dragged over', async () => {
      await show([bed({ name: 'Bed 1' })]);

      await fireEvent.dragOver(card(), { dataTransfer: { files: [], types: ['Files'] } });
      expect(screen.getByText('Drop G-code or the saved .3mf on Bed 1')).toBeInTheDocument();
      await fireEvent.dragLeave(card(), { relatedTarget: null });
      expect(screen.queryByText('Drop G-code or the saved .3mf on Bed 1')).toBeNull();
    });

    it('takes no file on a bed that is printing', async () => {
      await show([bed({ name: 'Bed 1', status: 'printing' })]);

      await fireEvent.dragOver(card(), { dataTransfer: { files: [], types: ['Files'] } });
      expect(screen.queryByText(/Drop G-code/)).toBeNull();
      await drop(card(), [gcode]);
      await settle();
      expect(api.uploadGcode).not.toHaveBeenCalled();
    });

    it('uploads files picked with the button', async () => {
      const user = userEvent.setup();
      const { container } = await show([MATCHED]);
      api.uploadGcode.mockResolvedValue(bed());
      api.uploadProject.mockResolvedValue(bed());
      const input = container.querySelector<HTMLInputElement>('#files-b1')!;
      const clicked = vi.fn();
      input.addEventListener('click', clicked);

      await user.click(screen.getByRole('button', { name: 'Upload G-code and project' }));
      expect(clicked).toHaveBeenCalledOnce();
      expect(input).toHaveAttribute('accept', '.bgcode,.gcode,.gco,.g,.3mf');
      expect(input.multiple).toBe(true);
      await user.upload(input, [gcode, project]);

      await waitFor(() => expect(toastSpy.success).toHaveBeenCalledWith('project and G-code of Bed 1 saved.'));
    });

    it('offers to replace the G-code of a sliced bed, and to upload the saved project', async () => {
      await show([SLICED]);

      expect(screen.getByRole('button', { name: 'Replace G-code and project' })).toBeInTheDocument();
      expect(screen.getByRole('button', { name: 'Upload the saved project' })).toBeInTheDocument();
    });
  });

  describe('a printing bed', () => {
    const PRINTING = bed({
      id: 'b1',
      name: 'Bed 1',
      status: 'printing',
      device: 'd1',
      started_by: 'user:dana',
      started_at: '2026-11-02T09:30:00Z',
      parts: [
        bedPart({ part_id: 'p1', name: 'bracket.stl', object: 'bracket', object_id: 0 }),
        bedPart({ part_id: 'p2', name: 'hinge.stl', result: 'dropped', cancelled: true }),
        bedPart({ part_id: 'p3', name: 'lid.stl', result: 'again' }),
      ],
    });
    const PRINTER = device({ id: 'd1', name: 'Printer One', model: 'MK4S', state: { '/state': 'PRINTING', '/job/progress': 42 } });

    it('follows the printer and its progress', async () => {
      await show([PRINTING], [PRINTER]);

      expect(screen.getByText('Printer One')).toBeInTheDocument();
      expect(screen.getByText('PRINTING')).toBeInTheDocument();
      expect(screen.getByText(/^Started .* by dana$/)).toBeInTheDocument();
      expect(screen.getByRole('progressbar', { name: 'Progress of Bed 1' })).toHaveAttribute('aria-valuenow', '42');
    });

    it('shows the printer’s camera, and hides it with the Cameras switch', async () => {
      const user = userEvent.setup();
      ({ api } = holdFakeApi({ devices: [PRINTER] }));
      api.beds.mockResolvedValue({ beds: [PRINTING] });
      api.cameras.mockResolvedValue(new Map([['d1', { name: 'cam one', stream: false, snapshot: true }]]));
      render(BedsTab);
      await settle();

      const img = screen.getByRole('img', { name: 'Camera of Printer One' });
      expect(img.getAttribute('src')).toMatch(new RegExp(`^${ORIGIN}/api/v1/cameras/cam%20one/snapshot\\?t=\\d+$`));
      await user.click(screen.getByRole('switch', { name: 'Cameras' }));
      expect(screen.queryByRole('img', { name: 'Camera of Printer One' })).toBeNull();
    });

    it('streams a camera that can stream', async () => {
      ({ api } = holdFakeApi({ devices: [PRINTER] }));
      api.beds.mockResolvedValue({ beds: [PRINTING] });
      api.cameras.mockResolvedValue(new Map([['d1', { name: 'cam', stream: true, snapshot: true }]]));
      render(BedsTab);
      await settle();

      expect(screen.getByRole('img', { name: 'Camera of Printer One' })).toHaveAttribute('src', `${ORIGIN}/api/v1/cameras/cam/stream`);
    });

    it('marks the bed as done after a warning', async () => {
      const user = userEvent.setup();
      await show([PRINTING], [PRINTER]);
      api.finishBed.mockResolvedValue(bed({ status: 'finished' }));

      await user.click(screen.getByRole('button', { name: 'Mark as done' }));
      expect(within(confirmDialog()).getByText('Mark Bed 1 as done?')).toBeInTheDocument();
      expect(within(confirmDialog()).getByText(/The printer may still be printing it\./)).toBeInTheDocument();
      await user.click(within(confirmDialog()).getByRole('button', { name: 'Mark as done' }));

      expect(api.finishBed).toHaveBeenCalledWith('b1');
      await waitFor(() => expect(api.beds).toHaveBeenCalledTimes(2));
    });

    it('takes a bed that never printed back to prepared', async () => {
      const user = userEvent.setup();
      await show([PRINTING], [PRINTER]);
      api.resetBed.mockResolvedValue(bed({ status: 'prepared' }));

      await user.click(screen.getByRole('button', { name: 'Not printing?' }));
      expect(within(confirmDialog()).getByText('Take Bed 1 back to prepared?')).toBeInTheDocument();
      await user.click(within(confirmDialog()).getByRole('button', { name: 'Back to prepared' }));

      expect(api.resetBed).toHaveBeenCalledWith('b1');
    });

    it('draws the parts taken off the print', async () => {
      await show([PRINTING], [PRINTER]);

      expect(screen.getByText('· not printed, skipped on the printer')).toBeInTheDocument();
      expect(screen.getByText('· to print again')).toBeInTheDocument();
      expect(screen.getByText('hinge.stl', { selector: '.line-through' })).toBeInTheDocument();
      expect(screen.getByText('lid.stl', { selector: '.line-through' })).toBeInTheDocument();
      // Only a part still on the print can be taken off.
      expect(screen.getAllByRole('button', { name: /^Take .* off Bed 1$/ }).map((b) => b.getAttribute('aria-label'))).toEqual([
        'Take bracket.stl off Bed 1',
      ]);
    });

    describe('taking a part off', () => {
      const openDrop = async (user: ReturnType<typeof userEvent.setup>) => {
        await user.click(screen.getByRole('button', { name: 'Take bracket.stl off Bed 1' }));
        return screen.getByRole('dialog');
      };

      it('offers a reprint or none, and to cancel the object on the printer', async () => {
        const user = userEvent.setup();
        await show([PRINTING], [PRINTER]);

        const dialog = await openDrop(user);

        expect(within(dialog).getByRole('heading', { name: 'Take bracket.stl off Bed 1?' })).toBeInTheDocument();
        expect(within(dialog).getByText('PR-1 Bracket for the shelf, Alice Example · object 0 on the printer')).toBeInTheDocument();
        const radios = within(dialog).getAllByRole('radio');
        expect(radios.map((r) => r.closest('label')!.textContent.replace(/\s+/g, ' ').trim())).toEqual([
          'Reprint: gets dropped from the current bed.',
          "Don't reprint: gets dropped from its request.",
        ]);
        expect(radios[0]).toHaveAttribute('aria-checked', 'true');
        const cancel = within(dialog).getByRole('checkbox', { name: 'Also cancel the object on the printer' });
        expect(cancel).toHaveAttribute('aria-checked', 'true');
        expect(cancel).toBeEnabled();
        expect(within(dialog).getByText('The printer skips the object for the rest of the print.')).toBeInTheDocument();
      });

      it('takes the part off for a reprint and skips it on the printer', async () => {
        const user = userEvent.setup();
        await show([PRINTING], [PRINTER]);
        api.dropPart.mockResolvedValue(PRINTING);

        const dialog = await openDrop(user);
        await user.click(within(dialog).getByRole('button', { name: 'Take it off' }));

        expect(api.dropPart).toHaveBeenCalledWith('b1', 'r1', 'p1', 'again', true);
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
      });

      it('drops the part from its request, leaving the printer alone', async () => {
        const user = userEvent.setup();
        await show([PRINTING], [PRINTER]);
        api.dropPart.mockResolvedValue(PRINTING);

        const dialog = await openDrop(user);
        await user.click(within(dialog).getByRole('radio', { name: /Don't reprint/ }));
        await user.click(within(dialog).getByRole('checkbox', { name: 'Also cancel the object on the printer' }));
        await user.click(within(dialog).getByRole('button', { name: 'Take it off' }));

        expect(api.dropPart).toHaveBeenCalledWith('b1', 'r1', 'p1', 'dropped', false);
      });

      it.each([
        [
          'the G-code names no object for the part',
          { ...PRINTING, parts: [bedPart({ part_id: 'p1', name: 'bracket.stl' })] },
          PRINTER,
          'The G-code does not name this part, so the printer cannot be told which object to skip.',
        ],
        ['the printer is away', PRINTING, { ...PRINTER, connected: false }, 'The printer is not connected.'],
        ['the printer cannot skip an object', PRINTING, { ...PRINTER, capabilities: [] }, 'This printer cannot skip one object of a print.'],
      ])('cannot cancel on the printer when %s', async (_why, theBed, printer, text) => {
        const user = userEvent.setup();
        await show([theBed], [printer as Device]);
        api.dropPart.mockResolvedValue(theBed);

        const dialog = await openDrop(user);
        const cancel = within(dialog).getByRole('checkbox', { name: 'Also cancel the object on the printer' });
        expect(cancel).toBeDisabled();
        expect(cancel).toHaveAttribute('aria-checked', 'false');
        expect(within(dialog).getByText(text)).toBeInTheDocument();

        await user.click(within(dialog).getByRole('button', { name: 'Take it off' }));
        expect(api.dropPart).toHaveBeenCalledWith('b1', 'r1', 'p1', 'again', false);
      });

      it('keeps the dialog and says why when it is refused', async () => {
        const user = userEvent.setup();
        await show([PRINTING], [PRINTER]);
        api.dropPart.mockRejectedValue({ problem: { detail: 'The print has ended.' } });

        const dialog = await openDrop(user);
        await user.click(within(dialog).getByRole('button', { name: 'Take it off' }));

        expect(await screen.findByText('The print has ended.')).toBeInTheDocument();
        expect(screen.getByRole('dialog')).toBeInTheDocument();
      });

      it('closes without taking anything off', async () => {
        const user = userEvent.setup();
        await show([PRINTING], [PRINTER]);

        const dialog = await openDrop(user);
        await user.click(within(dialog).getAllByRole('button', { name: 'Cancel' })[0]!);

        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(api.dropPart).not.toHaveBeenCalled();
      });
    });
  });

  it('gives up a bed, its parts going back to waiting', async () => {
    const user = userEvent.setup();
    await show([bed({ name: 'Bed 1' })]);
    api.archiveBed.mockResolvedValue(bed({ status: 'archived' }));

    await user.click(screen.getByRole('button', { name: 'Give up' }));
    expect(within(confirmDialog()).getByText('Give up Bed 1?')).toBeInTheDocument();
    expect(within(confirmDialog()).getByText('Its parts go back to waiting for a bed.')).toBeInTheDocument();
    await user.click(within(confirmDialog()).getByRole('button', { name: 'Give up' }));

    expect(api.archiveBed).toHaveBeenCalledWith('b1');
  });
});
