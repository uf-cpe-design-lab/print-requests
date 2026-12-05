import { render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';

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
    expect(item('bracket.stl')).toHaveTextContent('· PR-1 Alice Example');
    expect(item('lid.stl')).toHaveTextContent('· PR-2 Bob Example');
    expect(screen.queryByText('gone.stl')).toBeNull();
    expect(screen.queryByText('again.stl')).toBeNull();
  });

  it('comes with the printer’s verdict ticked and marks the cancelled object', () => {
    show();

    expect(within(item('bracket.stl #2')).getByRole('checkbox')).toHaveAttribute('aria-checked', 'true');
    expect(within(item('bracket.stl #2')).getByText('reprint')).toBeInTheDocument();
    expect(within(item('bracket.stl #2')).getByText('cancelled on the printer')).toBeInTheDocument();
    expect(within(item('bracket.stl')).getByText('good')).toBeInTheDocument();
    expect(within(item('bracket.stl')).queryByText('cancelled on the printer')).toBeNull();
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
});
