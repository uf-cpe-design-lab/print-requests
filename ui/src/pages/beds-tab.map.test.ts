import { render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { Bed, Candidate } from '../lib/types';
import { holdFakeApi, type FakeApi } from '../test/fake-api';
import { bed, bedPart, candidate, choice, device, part } from '../test/fixtures';
import { settle } from '../test/ui';
import BedsTab from './beds-tab.svelte';

// The 3D preview a part's name opens has no WebGL in jsdom.
vi.mock('../../node_modules/@prusa/connect-ui/dist/primitives/model-viewer/viewer.js', () => ({
  createViewer: () => undefined,
  rgbOf: () => undefined,
  liftDark: (c: unknown) => c,
}));

const SQUARE = (x: number, y: number): [number, number][] => [
  [x, y],
  [x + 20, y],
  [x + 20, y + 20],
  [x, y + 20],
];

const PRINTING = bed({
  id: 'b1',
  name: 'Bed 1',
  status: 'printing',
  device: 'd1',
  material: 'PLA Orange',
  gcode: {
    name: 'bed-b1.bgcode',
    size: 1,
    objects: [
      { id: 0, name: 'bracket', polygon: SQUARE(10, 10) },
      { id: 1, name: 'hinge', polygon: SQUARE(50, 10) },
      { id: 2, name: 'lid', polygon: SQUARE(90, 10) },
      { id: 3, name: 'peg' },
    ],
    bed: [
      [0, 0],
      [250, 0],
      [250, 210],
      [0, 210],
    ],
  },
  parts: [
    bedPart({ part_id: 'p1', file_id: 'f1', name: 'bracket.stl', object: 'bracket', object_id: 0 }),
    bedPart({ part_id: 'p2', file_id: 'f2', name: 'hinge.stl', object: 'hinge', object_id: 1, choices: ['PETG Blue'] }),
    bedPart({ part_id: 'p3', name: 'lid.stl', object: 'lid', object_id: 2, result: 'again' }),
  ],
});

const map = (inside: HTMLElement | Document = document) =>
  within(inside as HTMLElement).queryByRole('group', { name: 'Objects on the bed, seen from above' });
const object = (id: number, inside: ParentNode = document) =>
  [...inside.querySelectorAll<SVGGElement>('svg > g')].find((g) => g.getAttribute('aria-label')?.startsWith(`Object ${id}:`))!;
const lit = (id: number, inside: ParentNode = document) => object(id, inside).querySelector('polygon')!.classList.contains('stroke-primary');
/** A part's chip on a bed card. */
const chip = (name: string) => screen.getByText(name, { selector: 'li.rounded-badge span' }).closest('li')!;

describe('BedsTab bed map', () => {
  let api: FakeApi;

  /** Draws the beds; `plate` presses every bed's Plate button. */
  const show = async (beds: Bed[], waiting: Candidate[] = [], { plate = true } = {}) => {
    ({ api } = holdFakeApi({ devices: [device({ id: 'd1', name: 'Printer One', state: { '/state': 'PRINTING' } })] }));
    api.beds.mockResolvedValue({ beds });
    api.candidates.mockResolvedValue({ candidates: waiting });
    api.materials.mockResolvedValue({
      catalog: { ready: true, choices: [choice({ name: 'PLA Orange', color: '#fa6831ff' }), choice({ name: 'PETG Blue', color: '#1050c0ff' })] },
      any_material: '*',
    });
    render(BedsTab);
    await settle();
    if (plate) {
      const user = userEvent.setup();
      for (const button of screen.queryAllByRole('button', { name: 'Plate' })) await user.click(button);
    }
  };

  beforeEach(() => {
    vi.stubGlobal('open', vi.fn());
  });

  describe('the Plate button', () => {
    it('hides the plate until asked, one bed at a time', async () => {
      const user = userEvent.setup();
      await show([PRINTING, { ...PRINTING, id: 'b2', name: 'Bed 2', created_at: '2026-12-01T00:00:00Z' }], [], { plate: false });

      const [first, second] = screen.getAllByRole('button', { name: 'Plate' });
      expect(first).toHaveAttribute('aria-pressed', 'false');
      expect(map()).toBeNull();

      await user.click(first!);
      expect(first).toHaveAttribute('aria-pressed', 'true');
      expect(second).toHaveAttribute('aria-pressed', 'false');
      expect(document.querySelectorAll('figure')).toHaveLength(1);
      expect(first!.closest('[data-slot="card"]')!.querySelector('figure')).not.toBeNull();

      await user.click(first!);
      expect(first).toHaveAttribute('aria-pressed', 'false');
      expect(map()).toBeNull();
    });

    it('is offered only for a bed whose G-code has outlines', async () => {
      await show(
        [PRINTING, { ...PRINTING, id: 'b2', name: 'Bed 2', created_at: '2026-12-01T00:00:00Z', gcode: { name: 'bed-b2.bgcode', size: 1 } }],
        [],
        { plate: false },
      );

      expect(screen.getAllByRole('button', { name: 'Plate' })).toHaveLength(1);
    });

    it('reviews a finished bed on its plate, not the card’s', async () => {
      const user = userEvent.setup();
      await show([{ ...PRINTING, status: 'finished', outcome: 'finished' }], [], { plate: false });

      expect(screen.queryByText('Click a part on the plate to tick it for a reprint.')).toBeNull();
      await user.click(screen.getByRole('button', { name: 'Plate' }));

      expect(document.querySelectorAll('figure')).toHaveLength(1);
      expect(screen.getByText('Click a part on the plate to tick it for a reprint.')).toBeInTheDocument();
      await user.click(screen.getByRole('button', { name: 'Object 0: PR-1 bracket.stl' }));
      expect(screen.getByRole('button', { name: 'Save · 1 to reprint' })).toBeInTheDocument();
    });
  });

  describe('the map on a card', () => {
    it('draws the objects that have an outline, named after their parts, in their material’s colour', async () => {
      await show([PRINTING]);

      expect(map()).not.toBeNull();
      expect(object(0)).toHaveAttribute('aria-label', 'Object 0: PR-1 bracket.stl');
      expect(object(0).querySelector('polygon')).toHaveAttribute('fill', '#fa6831ff');
      expect(object(1).querySelector('polygon')).toHaveAttribute('fill', '#1050c0ff');
      expect(object(2)).toHaveAttribute('aria-label', 'Object 2: PR-1 lid.stl, taken off the bed');
      expect(object(3)).toBeUndefined();
      expect(screen.getByText('1 object without an outline in the G-code')).toBeInTheDocument();
    });

    it('crosses an object the printer skipped, and its part’s chip', async () => {
      await show([
        {
          ...PRINTING,
          objects: [{ id: 1, name: 'hinge', cancelled: true }],
          parts: [PRINTING.parts[0]!, { ...PRINTING.parts[1]!, cancelled: true, result: 'dropped' }],
        },
      ]);

      expect(object(1)).toHaveAttribute('aria-label', 'Object 1: PR-1 hinge.stl, skipped on the printer, taken off the bed');
      expect(within(chip('hinge.stl')).getByTitle('Skipped on the printer')).toHaveTextContent('✕');
      expect(within(chip('bracket.stl')).queryByTitle('Skipped on the printer')).toBeNull();
    });

    it('takes a skip the printer reported even when the part does not know it', async () => {
      await show([{ ...PRINTING, objects: [{ id: 0, name: 'bracket', cancelled: true }] }]);

      expect(object(0)).toHaveAttribute('role', 'img');
      expect(object(0).getAttribute('aria-label')).toContain('skipped on the printer');
    });

    it('numbers each chip with its object once the bed is sliced, not on a draft', async () => {
      await show([PRINTING, { ...PRINTING, id: 'b2', name: 'Draft bed', status: 'draft', parts: [bedPart({ part_id: 'p9', name: 'draft.stl', object_id: 5 })] }]);

      expect(within(chip('bracket.stl')).getByTitle('Object 0 on the printer')).toHaveTextContent('(0)');
      expect(within(chip('hinge.stl')).getByTitle('Object 1 on the printer')).toHaveTextContent('(1)');
      expect(within(chip('draft.stl')).queryByTitle(/on the printer/)).toBeNull();
    });

    it('shows the map on a draft bed, with nothing to pick', async () => {
      await show([{ ...PRINTING, status: 'draft' }]);

      expect(map()).not.toBeNull();
      expect(object(0)).toHaveAttribute('role', 'img');
      expect(object(0)).not.toHaveAttribute('tabindex');
    });

    it('draws no map without an outline', async () => {
      await show([{ ...PRINTING, gcode: { ...PRINTING.gcode!, objects: [{ id: 0, name: 'bracket' }, { id: 1, name: 'hinge', polygon: [[0, 0], [1, 1]] }] } }]);

      expect(map()).toBeNull();
    });

    it('offers no plate on a bed that was reviewed', async () => {
      const user = userEvent.setup();
      await show([{ ...PRINTING, status: 'reviewed' }]);

      await user.click(screen.getByRole('button', { name: 'Show' }));
      expect(screen.getByText('Bed 1')).toBeInTheDocument();
      expect(screen.queryByRole('button', { name: 'Plate' })).toBeNull();
      expect(map()).toBeNull();
    });
  });

  describe('hovering', () => {
    it('lights a part’s chip, its object and its review row together on a bed to review', async () => {
      const user = userEvent.setup();
      await show([{ ...PRINTING, status: 'finished', outcome: 'finished' }]);
      const row = () => screen.getAllByText('hinge.stl', { selector: '[tabindex]' }).at(-1)!.closest('label')!;

      // From the chip: the object and the row.
      await user.hover(screen.getAllByText('hinge.stl', { selector: '[tabindex]' })[0]!);
      expect(lit(1)).toBe(true);
      expect(row()).toHaveClass('ring-2');
      await user.unhover(screen.getAllByText('hinge.stl', { selector: '[tabindex]' })[0]!);
      expect(lit(1)).toBe(false);
      expect(row()).not.toHaveClass('ring-2');

      // From the row: the object and the chip.
      await user.hover(row());
      expect(lit(1)).toBe(true);
      expect(chip('hinge.stl')).toHaveClass('ring-2');
      await user.unhover(row());

      // From the object: the chip and the row.
      await user.hover(screen.getByRole('button', { name: /^Object 1:/ }));
      expect(chip('hinge.stl')).toHaveClass('ring-2');
      expect(row()).toHaveClass('ring-2');
    });

    it('lights up a part’s object when its chip is hovered, and lets go', async () => {
      const user = userEvent.setup();
      await show([PRINTING]);

      expect(lit(1)).toBe(false);
      await user.hover(screen.getByText('hinge.stl', { selector: '[tabindex]' }));

      expect(lit(1)).toBe(true);
      expect(lit(0)).toBe(false);
      expect(chip('hinge.stl')).toHaveClass('ring-2', 'ring-primary');

      await user.unhover(screen.getByText('hinge.stl', { selector: '[tabindex]' }));
      expect(lit(1)).toBe(false);
      expect(chip('hinge.stl')).not.toHaveClass('ring-2');
    });

    it('lights up a part’s chip when its object is hovered', async () => {
      const user = userEvent.setup();
      await show([PRINTING]);

      await user.hover(object(0));

      expect(chip('bracket.stl')).toHaveClass('ring-2', 'ring-primary');
      expect(chip('hinge.stl')).not.toHaveClass('ring-2');
      expect(lit(0)).toBe(true);

      await user.unhover(object(0));
      expect(chip('bracket.stl')).not.toHaveClass('ring-2');
    });

    it('lights up nothing for a part the G-code names no object for', async () => {
      const user = userEvent.setup();
      await show([{ ...PRINTING, parts: [...PRINTING.parts, bedPart({ part_id: 'p4', name: 'loose.stl' })] }]);

      await user.hover(screen.getByText('loose.stl'));

      expect([0, 1, 2].map((id) => lit(id))).toEqual([false, false, false]);
    });

    it('keeps the light to its own bed', async () => {
      const user = userEvent.setup();
      const other = { ...PRINTING, id: 'b2', name: 'Bed 2', created_at: '2026-12-01T00:00:00Z', parts: [bedPart({ part_id: 'p8', name: 'other.stl', object_id: 0 })] };
      await show([PRINTING, other]);

      const [first, second] = [...document.querySelectorAll<HTMLElement>('figure')];
      await user.hover(object(0, first!));

      expect(lit(0, first!)).toBe(true);
      expect(lit(0, second!)).toBe(false);
      expect(chip('other.stl')).not.toHaveClass('ring-2');
    });
  });

  describe('picking an object', () => {
    it('opens the drop dialog for the clicked object’s part, its object lit on the map', async () => {
      const user = userEvent.setup();
      await show([PRINTING]);

      await user.click(screen.getByRole('button', { name: 'Object 1: PR-1 hinge.stl' }));

      const dialog = screen.getByRole('dialog');
      expect(within(dialog).getByRole('heading', { name: 'Take hinge.stl off Bed 1?' })).toBeInTheDocument();
      expect(within(dialog).getByText(/· object 1 on the printer$/)).toBeInTheDocument();
      expect(map(dialog)).not.toBeNull();
      expect(lit(1, dialog)).toBe(true);
      expect(lit(0, dialog)).toBe(false);
      // The map in the dialog only shows; nothing on it is picked.
      expect(within(dialog).queryByRole('button', { name: /^Object / })).toBeNull();
    });

    it('opens it from the keyboard', async () => {
      const user = userEvent.setup();
      await show([PRINTING]);

      screen.getByRole('button', { name: 'Object 0: PR-1 bracket.stl' }).focus();
      await user.keyboard('{Enter}');

      expect(within(screen.getByRole('dialog')).getByRole('heading', { name: 'Take bracket.stl off Bed 1?' })).toBeInTheDocument();
    });

    it('takes the picked part off the bed', async () => {
      const user = userEvent.setup();
      await show([PRINTING]);
      api.dropPart.mockResolvedValue(PRINTING);

      await user.click(screen.getByRole('button', { name: 'Object 1: PR-1 hinge.stl' }));
      await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Take it off' }));

      expect(api.dropPart).toHaveBeenCalledWith('b1', 'r1', 'p2', 'again', true);
    });

    it('opens nothing for a part already taken off', async () => {
      const user = userEvent.setup();
      await show([PRINTING]);

      await user.click(screen.getByRole('button', { name: 'Object 2: PR-1 lid.stl, taken off the bed' }));

      expect(screen.queryByRole('dialog')).toBeNull();
    });

    it('cannot pick an object the printer skipped', async () => {
      const user = userEvent.setup();
      await show([{ ...PRINTING, objects: [{ id: 1, name: 'hinge', cancelled: true }] }]);

      expect(screen.queryByRole('button', { name: /^Object 1:/ })).toBeNull();
      await user.click(object(1));

      expect(screen.queryByRole('dialog')).toBeNull();
    });

    it('can pick on a bed still sending', async () => {
      const user = userEvent.setup();
      await show([{ ...PRINTING, status: 'sending' }]);

      await user.click(screen.getByRole('button', { name: 'Object 0: PR-1 bracket.stl' }));

      expect(screen.getByRole('dialog')).toBeInTheDocument();
    });

    it('shows the plate in the dialog even while the card’s plate is closed', async () => {
      const user = userEvent.setup();
      await show([PRINTING], [], { plate: false });

      await user.click(screen.getByRole('button', { name: 'Take hinge.stl off Bed 1' }));

      const dialog = screen.getByRole('dialog');
      expect(map(dialog)).not.toBeNull();
      expect(lit(1, dialog)).toBe(true);
      expect(document.querySelectorAll('figure')).toHaveLength(1);
    });

    it('shows no map in the dialog when the G-code has no outlines', async () => {
      const user = userEvent.setup();
      await show([{ ...PRINTING, gcode: { name: 'bed-b1.bgcode', size: 1 } }]);

      await user.click(screen.getByRole('button', { name: 'Take bracket.stl off Bed 1' }));

      await waitFor(() => expect(screen.getByRole('dialog')).toBeInTheDocument());
      expect(map(screen.getByRole('dialog'))).toBeNull();
    });
  });

  describe('compact columns', () => {
    it('scrolls the waiting list and each column on its own, with small chips', async () => {
      await show([PRINTING], [candidate()], { plate: false });

      const waiting = screen.getByRole('listitem', { name: 'Waiting for a bed' });
      expect(waiting.querySelector('div.overflow-y-auto')).toHaveClass('max-h-[calc(100dvh-15rem)]');
      const printing = screen.getByRole('listitem', { name: 'Printing' });
      expect(printing.querySelector('ul')).toHaveClass('max-h-[calc(100dvh-15rem)]', 'overflow-y-auto');
      expect(chip('bracket.stl').parentElement).toHaveClass('text-[11px]');
    });
  });

  describe('long names', () => {
    it('cuts long names short, keeping the whole name as a title', async () => {
      const long = 'A bed with a very long name that will not fit in its column';
      await show(
        [{ ...PRINTING, name: long, gcode: { ...PRINTING.gcode!, name: 'bed-b1_a_very_long_gcode_file_name_from_the_slicer.bgcode' } }],
        [candidate({ title: 'A request title that goes on and on', requester: 'Someone With A Long Name', part: part({ file_id: 'f7' }) })],
      );

      expect(screen.getByTitle(long)).toHaveClass('min-w-0', 'truncate');
      expect(screen.getByTitle('bed-b1_a_very_long_gcode_file_name_from_the_slicer.bgcode')).toHaveClass('min-w-0', 'truncate');
      expect(chip('bracket.stl')).toHaveClass('max-w-full', 'min-w-0');
      expect(screen.getByTitle('A request title that goes on and on')).toHaveClass('min-w-0', 'truncate');
      expect(screen.getByText('Someone With A Long Name')).toHaveClass('min-w-0', 'truncate');
    });

    it('previews a waiting part’s model from its name', async () => {
      const user = userEvent.setup();
      await show([], [candidate({ part: part({ id: 'p5', name: 'gear.stl', file_id: 'f-gear' }) })]);

      await user.hover(screen.getByText('gear.stl', { selector: '[tabindex]' }));

      await waitFor(() => expect(api.fileMesh).toHaveBeenCalledWith('r1', 'f-gear'));
    });
  });
});
