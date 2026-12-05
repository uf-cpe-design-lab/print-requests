import { render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { MapObject } from '../components/bed-map.svelte';
import type { Bed } from '../lib/types';
import { holdFakeApi, type FakeApi } from '../test/fake-api';
import { bed, bedPart } from '../test/fixtures';
import BedReview from './bed-review.svelte';

const ENDED = bed({
  id: 'b1',
  status: 'finished',
  outcome: 'finished',
  objects: [
    { id: 0, name: 'bracket', cancelled: false },
    { id: 1, name: 'hinge', cancelled: true },
  ],
  parts: [
    bedPart({ request_id: 'r1', part_id: 'p1', name: 'bracket.stl', object: 'bracket' }),
    bedPart({ request_id: 'r1', part_id: 'p2', name: 'bracket.stl', copy: 2, object: 'hinge', result: 'reprint' }),
    bedPart({ request_id: 'r2', part_id: 'p3', label: 'PR-2', requester: 'Bob Example', name: 'lid.stl' }),
    bedPart({ request_id: 'r2', part_id: 'p4', name: 'gone.stl', result: 'dropped' }),
    bedPart({ request_id: 'r2', part_id: 'p5', name: 'again.stl', result: 'again' }),
  ],
});

const item = (name: string) => screen.getByText(name, { selector: '.font-medium' }).closest('label')!;

describe('BedReview', () => {
  let api: FakeApi;
  let ondone: ReturnType<typeof vi.fn<() => void>>;

  const show = (theBed: Bed = ENDED, large = false) => render(BedReview, { props: { bed: theBed, ondone, large } });

  beforeEach(() => {
    ({ api } = holdFakeApi());
    ondone = vi.fn<() => void>();
  });

  it('lists the parts to review, leaving out those taken off the print', () => {
    show();

    expect(screen.getAllByRole('checkbox')).toHaveLength(3);
    expect(screen.getByText('Tick the parts that did not come out right. The rest are marked printed.')).toBeInTheDocument();
    expect(item('bracket.stl')).toHaveTextContent('PR-1 Alice Example');
    expect(item('lid.stl')).toHaveTextContent('PR-2 Bob Example');
    expect(screen.queryByText('gone.stl')).toBeNull();
    expect(screen.queryByText('again.stl')).toBeNull();
  });

  it('comes with the printer’s verdict ticked and marks the cancelled object', () => {
    show();

    expect(within(item('bracket.stl #2')).getByRole('checkbox')).toHaveAttribute('aria-checked', 'true');
    expect(within(item('bracket.stl #2')).getByText('reprint')).toBeInTheDocument();
    expect(within(item('bracket.stl #2')).getByText('skipped')).toHaveAttribute('title', 'Cancelled on the printer');
    expect(within(item('bracket.stl')).getByText('good')).toBeInTheDocument();
    expect(within(item('bracket.stl')).queryByText('skipped')).toBeNull();
    expect(screen.getByRole('button', { name: 'Save · 1 to reprint' })).toBeInTheDocument();
  });

  it('says so for a print that did not finish', () => {
    show({ ...ENDED, outcome: 'stopped' });

    expect(screen.getByText('The print stopped.')).toBeInTheDocument();
    expect(screen.getByText(/Every part is ticked for a reprint; untick the good ones\./)).toBeInTheDocument();
  });

  it('saves the parts ticked for a reprint with a note', async () => {
    const user = userEvent.setup();
    show();
    api.reviewBed.mockResolvedValue(ENDED);

    await user.click(within(item('lid.stl')).getByRole('checkbox'));
    expect(within(item('lid.stl')).getByText('reprint')).toBeInTheDocument();
    await user.click(within(item('bracket.stl #2')).getByRole('checkbox'));
    await user.type(screen.getByRole('textbox', { name: 'Note' }), 'Lid warped');
    await user.click(screen.getByRole('button', { name: 'Save · 1 to reprint' }));

    expect(api.reviewBed).toHaveBeenCalledWith('b1', ['r2/p3'], 'Lid warped');
    expect(ondone).toHaveBeenCalledOnce();
  });

  it('saves a bed where everything came out', async () => {
    const user = userEvent.setup();
    show({ ...ENDED, parts: [bedPart()] });
    api.reviewBed.mockResolvedValue(ENDED);

    await user.click(screen.getByRole('button', { name: 'All good, save' }));

    expect(api.reviewBed).toHaveBeenCalledWith('b1', [], '');
  });

  it('says why the review was refused', async () => {
    const user = userEvent.setup();
    show();
    api.reviewBed.mockRejectedValue({ problem: { detail: 'The bed was reviewed already.' } });

    await user.click(screen.getByRole('button', { name: 'Save · 1 to reprint' }));

    expect(await screen.findByText('The bed was reviewed already.')).toBeInTheDocument();
    expect(ondone).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.getByRole('button', { name: 'Save · 1 to reprint' })).toBeEnabled());
  });

  it('keeps what staff ticked when the bed is read again', async () => {
    const user = userEvent.setup();
    const { rerender } = show();

    await user.click(within(item('lid.stl')).getByRole('checkbox'));
    await rerender({ bed: { ...ENDED, parts: ENDED.parts.map((p) => ({ ...p, result: '' as const })) }, ondone });

    expect(within(item('lid.stl')).getByRole('checkbox')).toHaveAttribute('aria-checked', 'true');
    expect(within(item('bracket.stl #2')).getByRole('checkbox')).toHaveAttribute('aria-checked', 'true');
  });

  it('draws larger for the printer station', () => {
    show(ENDED, true);

    expect(item('lid.stl')).toHaveClass('py-3', 'text-base');
    expect(screen.getByRole('button', { name: 'Save · 1 to reprint' })).toHaveAttribute('data-size', 'lg');
  });
  describe('the plate', () => {
    const SQUARE = (x: number): [number, number][] => [
      [x, 10],
      [x + 20, 10],
      [x + 20, 30],
      [x, 30],
    ];
    const PLATED: Bed = {
      ...ENDED,
      objects: [],
      parts: [
        bedPart({ part_id: 'p1', name: 'bracket.stl', object_id: 0 }),
        bedPart({ part_id: 'p2', name: 'hinge.stl', object_id: 1, result: 'reprint' }),
        bedPart({ part_id: 'p3', name: 'gone.stl', object_id: 2, result: 'dropped' }),
      ],
    };
    const OBJECTS: MapObject[] = [
      { id: 0, name: 'bracket', label: 'PR-1 bracket.stl', polygon: SQUARE(10) },
      { id: 1, name: 'hinge', label: 'PR-1 hinge.stl', polygon: SQUARE(50) },
      { id: 2, name: 'gone', label: 'PR-1 gone.stl', polygon: SQUARE(90) },
    ];
    const object = (id: number) => document.querySelector<SVGGElement>(`svg > g[aria-label^="Object ${id}:"]`)!;
    const plated = (showPlate = true) => render(BedReview, { props: { bed: PLATED, ondone, objects: OBJECTS, showPlate } });

    it('shows no plate unless asked', () => {
      plated(false);

      expect(document.querySelector('figure')).toBeNull();
      expect(screen.queryByText('Click a part on the plate to tick it for a reprint.')).toBeNull();
    });

    it('draws the plate with the ticked parts in red', () => {
      plated();

      expect(screen.getByText('Click a part on the plate to tick it for a reprint.')).toBeInTheDocument();
      expect(object(1)).toHaveAttribute('aria-label', 'Object 1: PR-1 hinge.stl, ticked');
      expect(object(1).querySelector('polygon')).toHaveClass('text-destructive');
      expect(object(0).getAttribute('aria-label')).not.toContain('ticked');
    });

    it('ticks and unticks a part by its object', async () => {
      const user = userEvent.setup();
      plated();

      await user.click(screen.getByRole('button', { name: 'Object 0: PR-1 bracket.stl' }));
      expect(within(item('bracket.stl')).getByRole('checkbox')).toHaveAttribute('aria-checked', 'true');
      expect(object(0)).toHaveAttribute('aria-label', 'Object 0: PR-1 bracket.stl, ticked');
      expect(screen.getByRole('button', { name: 'Save · 2 to reprint' })).toBeInTheDocument();

      screen.getByRole('button', { name: 'Object 1: PR-1 hinge.stl, ticked' }).focus();
      await user.keyboard('{Enter}');
      expect(within(item('hinge.stl')).getByRole('checkbox')).toHaveAttribute('aria-checked', 'false');
      expect(screen.getByRole('button', { name: 'Save · 1 to reprint' })).toBeInTheDocument();
    });

    it('follows a tick made in the list', async () => {
      const user = userEvent.setup();
      plated();

      await user.click(within(item('bracket.stl')).getByRole('checkbox'));

      expect(object(0).getAttribute('aria-label')).toMatch(/, ticked$/);
    });

    it('ticks nothing for the object of a part taken off the print', async () => {
      const user = userEvent.setup();
      plated();

      await user.click(screen.getByRole('button', { name: 'Object 2: PR-1 gone.stl' }));

      expect(screen.getByRole('button', { name: 'Save · 1 to reprint' })).toBeInTheDocument();
    });

    it('lights up a row’s object, and an object’s row', async () => {
      const user = userEvent.setup();
      plated();

      await user.hover(item('bracket.stl'));
      expect(object(0).querySelector('polygon')).toHaveClass('stroke-primary');
      expect(item('bracket.stl')).toHaveClass('ring-2');
      await user.unhover(item('bracket.stl'));
      expect(object(0).querySelector('polygon')).not.toHaveClass('stroke-primary');

      await user.hover(object(1));
      expect(item('hinge.stl')).toHaveClass('ring-2', 'ring-primary');
      expect(item('bracket.stl')).not.toHaveClass('ring-2');
    });

    it('names each row’s object, cut short', () => {
      plated();

      const line = within(item('hinge.stl')).getByText('PR-1 Alice Example · object 1');
      expect(line).toHaveClass('truncate');
      expect(screen.getByText('hinge.stl', { selector: '.font-medium' })).toHaveClass('min-w-0', 'truncate');
    });
  });
});
