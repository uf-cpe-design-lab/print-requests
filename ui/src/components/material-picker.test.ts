import { render, screen, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { Choice } from '../lib/types';
import { choice } from '../test/fixtures';
import { holdFakeApi } from '../test/fake-api';
import PickerHarness from '../test/picker-harness.svelte';

const FEW: Choice[] = [
  choice({ name: 'PLA Orange', type: 'PLA' }),
  choice({ name: 'PETG Blue', type: 'PETG', color: '#1050c0ff' }),
  choice({ name: 'ASA Black', type: 'ASA', color: '#101010ff' }),
  choice({ name: 'PLA White', type: 'PLA', color: '#ffffffff' }),
];

// More than twelve, so the picker offers a search and type filters.
const MANY: Choice[] = [
  ...FEW,
  ...['Red', 'Green', 'Yellow', 'Grey', 'Purple'].map((c) => choice({ name: `PLA ${c}`, type: 'PLA' })),
  ...['Clear', 'Teal'].map((c) => choice({ name: `PETG ${c}`, type: 'PETG' })),
  choice({ name: 'Prusament PC Blend', type: 'PC' }),
  choice({ name: 'Flex Black', type: 'FLEX' }),
];

const chosen = () => JSON.parse(screen.getByTestId('value').textContent) as string[];
const pills = () => within(screen.getByRole('group', { name: 'Materials to choose from' }));
const chosenList = () => screen.queryByRole('list', { name: 'Chosen materials, first choice first' });

describe('MaterialPicker', () => {
  beforeEach(() => {
    holdFakeApi();
  });

  it('asks for a first choice, then backups, in the order pressed', async () => {
    const user = userEvent.setup();
    const onchange = vi.fn();
    render(PickerHarness, { props: { choices: FEW, onchange } });

    expect(screen.getByText('Press a material for the first choice.')).toBeInTheDocument();
    expect(chosenList()).toBeNull();

    await user.click(pills().getByRole('button', { name: 'PETG Blue, PETG' }));
    expect(onchange).toHaveBeenLastCalledWith(['PETG Blue']);
    expect(screen.getByText('Press another for backup 1.')).toBeInTheDocument();

    await user.click(pills().getByRole('button', { name: 'PLA Orange, PLA' }));
    expect(chosen()).toEqual(['PETG Blue', 'PLA Orange']);
    expect(screen.getByText('Press another for backup 2.')).toBeInTheDocument();

    const list = within(chosenList()!);
    expect(list.getAllByRole('listitem').map((li) => li.querySelector('[data-slot="material-pill-label"]')?.textContent)).toEqual([
      'PETG Blue',
      'PLA Orange',
    ]);
    expect(list.getByText('1')).toBeInTheDocument();
    expect(list.getByText('2')).toBeInTheDocument();
  });

  it('marks a chosen material and does not add it twice', async () => {
    const user = userEvent.setup({ pointerEventsCheck: 0 });
    const onchange = vi.fn();
    render(PickerHarness, { props: { choices: FEW, initial: ['PLA Orange'], onchange } });

    const taken = pills().getByRole('button', { name: 'PLA Orange, PLA' });
    expect(taken).toHaveAttribute('aria-pressed', 'true');
    expect(taken).toBeDisabled();
    await user.click(taken);
    expect(onchange).not.toHaveBeenCalled();
  });

  it('takes no more than the backups allow', async () => {
    const user = userEvent.setup({ pointerEventsCheck: 0 });
    const onchange = vi.fn();
    render(PickerHarness, { props: { choices: FEW, initial: ['PLA Orange', 'PETG Blue'], backups: 1, onchange } });

    expect(screen.getByText('All choices taken.')).toBeInTheDocument();
    for (const button of pills().getAllByRole('button')) expect(button).toBeDisabled();
    await user.click(pills().getByRole('button', { name: 'ASA Black, ASA' }));
    expect(onchange).not.toHaveBeenCalled();
  });

  it('allows a first choice and three backups by default', async () => {
    const user = userEvent.setup();
    render(PickerHarness, { props: { choices: FEW } });

    for (const name of ['PLA Orange, PLA', 'PETG Blue, PETG', 'ASA Black, ASA']) {
      await user.click(pills().getByRole('button', { name }));
    }
    expect(screen.getByText('Press another for backup 3.')).toBeInTheDocument();
    await user.click(pills().getByRole('button', { name: 'PLA White, PLA' }));
    expect(screen.getByText('All choices taken.')).toBeInTheDocument();
  });

  it('names the buttons by the material’s label', () => {
    render(PickerHarness, {
      props: {
        choices: [choice({ name: 'pla-orange', label: 'Prusament PLA Orange' }), choice({ name: 'petg-blue', label: 'PETG Blue' })],
        initial: ['pla-orange', 'petg-blue'],
      },
    });

    expect(screen.getByRole('button', { name: 'Make PETG Blue choice 1' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Remove Prusament PLA Orange' })).toBeInTheDocument();
  });

  it('moves a backup up and removes a choice', async () => {
    const user = userEvent.setup();
    render(PickerHarness, { props: { choices: FEW, initial: ['PLA Orange', 'PETG Blue', 'ASA Black'] } });

    // The first choice has nowhere to go up.
    expect(screen.queryByRole('button', { name: /Make PLA Orange choice/ })).toBeNull();

    await user.click(screen.getByRole('button', { name: 'Make ASA Black choice 2' }));
    expect(chosen()).toEqual(['PLA Orange', 'ASA Black', 'PETG Blue']);

    await user.click(screen.getByRole('button', { name: 'Make ASA Black choice 1' }));
    expect(chosen()).toEqual(['ASA Black', 'PLA Orange', 'PETG Blue']);

    await user.click(screen.getByRole('button', { name: 'Remove PLA Orange' }));
    expect(chosen()).toEqual(['ASA Black', 'PETG Blue']);

    await user.click(screen.getByRole('button', { name: 'Remove ASA Black' }));
    await user.click(screen.getByRole('button', { name: 'Remove PETG Blue' }));
    expect(chosen()).toEqual([]);
    expect(chosenList()).toBeNull();
  });

  it('offers no search for a short list', () => {
    render(PickerHarness, { props: { choices: FEW } });

    expect(screen.queryByRole('searchbox', { name: 'Search the materials' })).toBeNull();
    expect(screen.queryByRole('group', { name: 'Material type' })).toBeNull();
  });

  it('keeps the order the catalogue gives', () => {
    render(PickerHarness, { props: { choices: FEW } });

    expect(pills().getAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual([
      'PLA Orange, PLA',
      'PETG Blue, PETG',
      'ASA Black, ASA',
      'PLA White, PLA',
    ]);
  });

  describe('a long list', () => {
    it('searches forgivingly', async () => {
      const user = userEvent.setup();
      render(PickerHarness, { props: { choices: MANY } });

      await user.type(screen.getByRole('searchbox', { name: 'Search the materials' }), 'petg blu');

      expect(pills().getAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual(['PETG Blue, PETG']);
    });

    it('says so when nothing matches', async () => {
      const user = userEvent.setup();
      render(PickerHarness, { props: { choices: MANY } });

      await user.type(screen.getByRole('searchbox', { name: 'Search the materials' }), 'carbon fibre');

      expect(screen.getByText('No material matches.')).toBeInTheDocument();
    });

    it('keeps the chosen ones in sight while it filters', async () => {
      const user = userEvent.setup();
      render(PickerHarness, { props: { choices: MANY, initial: ['ASA Black'] } });

      await user.type(screen.getByRole('searchbox', { name: 'Search the materials' }), 'teal');

      expect(pills().getAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual([
        'ASA Black, ASA',
        'PETG Teal, PETG',
      ]);
    });

    it('filters by type, the types sorted, and All clears it', async () => {
      const user = userEvent.setup();
      render(PickerHarness, { props: { choices: MANY } });

      const types = within(screen.getByRole('group', { name: 'Material type' }));
      expect(types.getAllByRole('button').map((b) => b.textContent.trim())).toEqual(['All', 'ASA', 'FLEX', 'PC', 'PETG', 'PLA']);
      expect(types.getByRole('button', { name: 'All' })).toHaveAttribute('aria-pressed', 'true');

      await user.click(types.getByRole('button', { name: 'PETG' }));
      expect(types.getByRole('button', { name: 'PETG' })).toHaveAttribute('aria-pressed', 'true');
      expect(pills().getAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual([
        'PETG Blue, PETG',
        'PETG Clear, PETG',
        'PETG Teal, PETG',
      ]);

      // Pressing the chosen type again lets it go.
      await user.click(types.getByRole('button', { name: 'PETG' }));
      expect(pills().getAllByRole('button')).toHaveLength(MANY.length);

      await user.click(types.getByRole('button', { name: 'PC' }));
      await user.click(types.getByRole('button', { name: 'All' }));
      expect(pills().getAllByRole('button')).toHaveLength(MANY.length);
    });

    it('searches within a type', async () => {
      const user = userEvent.setup();
      render(PickerHarness, { props: { choices: MANY } });

      await user.click(within(screen.getByRole('group', { name: 'Material type' })).getByRole('button', { name: 'PLA' }));
      await user.type(screen.getByRole('searchbox', { name: 'Search the materials' }), 'black');

      expect(screen.getByText('No material matches.')).toBeInTheDocument();
    });
  });

  describe('No preference', () => {
    const WITH_ANY = [choice({ name: '*', type: undefined, color: undefined }), ...FEW];

    it('draws the * key as No preference, with no swatch', () => {
      render(PickerHarness, { props: { choices: WITH_ANY } });

      const any = pills().getByRole('button', { name: 'No preference' });
      expect(any.querySelector('[data-slot="material-swatch"]')).toBeNull();
      expect(any).toHaveAttribute('aria-pressed', 'false');
    });

    it('can be chosen like any material', async () => {
      const user = userEvent.setup();
      render(PickerHarness, { props: { choices: WITH_ANY } });

      await user.click(pills().getByRole('button', { name: 'No preference' }));
      expect(chosen()).toEqual(['*']);
      // The buttons beside it read the label too, not the kept key.
      expect(within(chosenList()!).getByRole('button', { name: 'Remove No preference' })).toBeInTheDocument();
    });
  });
});
