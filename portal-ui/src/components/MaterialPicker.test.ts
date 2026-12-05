import { render, screen, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';

import type { Material } from '../lib/types';
import { ANY, materials } from '../test/fixtures';
import MaterialPicker from './MaterialPicker.svelte';

/** A picker that keeps what is picked, as Question and FormPage do. */
function picker(props: { materials?: Material[]; value?: string[]; limit?: number } = {}) {
  const onchange = vi.fn();
  const result = render(MaterialPicker, {
    id: 'material',
    materials: props.materials ?? materials(),
    anyName: ANY,
    value: props.value ?? [],
    limit: props.limit ?? 4,
    onchange,
  });
  onchange.mockImplementation((value: string[]) => result.rerender({ value }));
  return { ...result, onchange, user: userEvent.setup() };
}

/** Many materials: no preference, then `count` PLAs and PETGs. */
const many = (count: number): Material[] => [
  { name: ANY, label: 'No preference', in_stock: true },
  ...Array.from({ length: count }, (_, i) => ({
    name: `Filament ${i + 1} ${i % 2 ? 'PETG' : 'PLA'}`,
    type: i % 2 ? 'PETG' : 'PLA',
    color: `#${String(i).padStart(2, '0')}0000`,
    in_stock: true,
  })),
];

const pill = (name: string) => screen.getByRole('button', { name });
const chosen = () => screen.queryByRole('list', { name: 'Chosen materials, in order' });
const chosenRows = () => within(chosen()!).getAllByRole('listitem').map((li) => li.textContent?.replace(/\s+/g, ' ').trim());

describe('MaterialPicker: offering', () => {
  it('offers every material in stock as a pill, with its type, in catalogue order', () => {
    picker();
    const names = screen.getAllByRole('button').map((b) => b.getAttribute('aria-label'));
    expect(names).toEqual([
      'No preference',
      'Prusament PLA Prusa Orange, PLA',
      'Prusament PLA Galaxy Black, PLA',
      'Prusament PETG Signal White, PETG',
      'ASA, grey, ASA',
    ]);
  });

  it('leaves out a material with no spool in stock', () => {
    picker();
    expect(screen.queryByText('Prusament PC Blend Natural')).not.toBeInTheDocument();
  });

  it('offers "No preference" (the key *) without choosing it for the requester', () => {
    const { onchange } = picker();
    expect(pill('No preference')).toHaveAttribute('aria-pressed', 'false');
    expect(chosen()).not.toBeInTheDocument();
    expect(screen.getByText('Pick your first choice.')).toBeInTheDocument();
    expect(onchange).not.toHaveBeenCalled();
  });

  it('draws a colour swatch on each material pill but not on "No preference"', () => {
    picker();
    const orange = pill('Prusament PLA Prusa Orange, PLA');
    expect(within(orange).getByRole('img', { hidden: true })).toHaveStyle({ backgroundColor: '#ff8800' });
    expect(within(pill('No preference')).queryByRole('img', { hidden: true })).not.toBeInTheDocument();
  });

  it('shows the label of a material when it has one rather than its name', () => {
    picker();
    expect(pill('ASA, grey, ASA')).toHaveTextContent('ASA, grey');
    expect(screen.queryByText('Generic ASA Grey')).not.toBeInTheDocument();
  });

  it('has no search box for a short list', () => {
    picker();
    expect(screen.queryByRole('textbox', { name: 'Search materials' })).not.toBeInTheDocument();
  });
});

describe('MaterialPicker: picking in order', () => {
  it('takes the first pill pressed as the first choice, then backups in order', async () => {
    const { user, onchange } = picker();
    await user.click(pill('Prusament PLA Prusa Orange, PLA'));
    expect(onchange).toHaveBeenLastCalledWith(['Prusament PLA Prusa Orange']);
    expect(screen.getByText('Pick a backup, or leave it at that.')).toBeInTheDocument();
    await user.click(pill('Prusament PETG Signal White, PETG'));
    await user.click(pill('No preference'));
    expect(onchange).toHaveBeenLastCalledWith(['Prusament PLA Prusa Orange', 'Prusament PETG Signal White', ANY]);
    expect(chosenRows()).toEqual([
      expect.stringMatching(/^1st Prusament PLA Prusa Orange PLA/),
      expect.stringMatching(/^Backup 1 Prusament PETG Signal White PETG/),
      expect.stringMatching(/^Backup 2 No preference/),
    ]);
  });

  it('stops offering a material once it is chosen', async () => {
    const { user } = picker();
    await user.click(pill('Prusament PLA Galaxy Black, PLA'));
    expect(screen.queryByRole('button', { name: 'Prusament PLA Galaxy Black, PLA' })).not.toBeInTheDocument();
    expect(within(chosen()!).getByText('Prusament PLA Galaxy Black')).toBeInTheDocument();
  });

  it('moves a backup earlier', async () => {
    const { user, onchange } = picker({ value: ['Prusament PLA Prusa Orange', 'Prusament PLA Galaxy Black'] });
    expect(screen.queryByRole('button', { name: 'Move Prusament PLA Prusa Orange earlier' })).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Move Prusament PLA Galaxy Black earlier' }));
    expect(onchange).toHaveBeenLastCalledWith(['Prusament PLA Galaxy Black', 'Prusament PLA Prusa Orange']);
    expect(chosenRows()[0]).toMatch(/^1st Prusament PLA Galaxy Black/);
  });

  it('removes a choice and offers it again', async () => {
    const { user, onchange } = picker({ value: ['Prusament PLA Prusa Orange', ANY] });
    await user.click(screen.getByRole('button', { name: 'Remove No preference' }));
    expect(onchange).toHaveBeenLastCalledWith(['Prusament PLA Prusa Orange']);
    expect(pill('No preference')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Remove Prusament PLA Prusa Orange' }));
    expect(onchange).toHaveBeenLastCalledWith([]);
    expect(chosen()).not.toBeInTheDocument();
  });

  it('stops at a first choice and limit - 1 backups', async () => {
    const { user, onchange } = picker({ limit: 2 });
    await user.click(pill('Prusament PLA Prusa Orange, PLA'));
    await user.click(pill('Prusament PLA Galaxy Black, PLA'));
    expect(onchange).toHaveBeenCalledTimes(2);
    expect(screen.getByText(/first choice and 1 backups/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /PETG/ })).not.toBeInTheDocument();
  });

  it('asks to remove the material to change it when only one is allowed', () => {
    picker({ limit: 1, value: [ANY] });
    expect(screen.getByText('Remove the material to choose another.')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Move/ })).not.toBeInTheDocument();
  });

  it('shows the photo of a chosen material that has one', () => {
    const { container } = picker({ value: ['Prusament PLA Prusa Orange'] });
    expect(container.querySelector('img[src="/material-images/mat-orange"]')).toBeInTheDocument();
  });
});

describe('MaterialPicker: many materials', () => {
  it('shows twelve at first and the rest on request', async () => {
    const { user } = picker({ materials: many(20) });
    expect(screen.getAllByRole('button', { name: /^Filament|No preference/ })).toHaveLength(12);
    await user.click(screen.getByRole('button', { name: 'Show all 21' }));
    expect(screen.getAllByRole('button', { name: /^Filament|No preference/ })).toHaveLength(21);
    await user.click(screen.getByRole('button', { name: 'Show fewer' }));
    expect(screen.getAllByRole('button', { name: /^Filament|No preference/ })).toHaveLength(12);
  });

  it('filters with the search box, forgiving typos, and counts the matches', async () => {
    const { user } = picker({ materials: [...materials(), ...many(10).slice(1)] });
    const search = screen.getByRole('textbox', { name: 'Search materials' });
    await user.type(search, 'ornge');
    expect(pill('Prusament PLA Prusa Orange, PLA')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Galaxy Black/ })).not.toBeInTheDocument();
    // "No preference" stays on offer whatever is typed.
    expect(pill('No preference')).toBeInTheDocument();
    expect(screen.getByText('2 of 15 match.')).toBeInTheDocument();
  });

  it('searches the type and the label too', async () => {
    const { user } = picker({ materials: [...materials(), ...many(10).slice(1)] });
    await user.type(screen.getByRole('textbox', { name: 'Search materials' }), 'grey');
    expect(pill('ASA, grey, ASA')).toBeInTheDocument();
    await user.clear(screen.getByRole('textbox', { name: 'Search materials' }));
    await user.type(screen.getByRole('textbox', { name: 'Search materials' }), 'petg');
    expect(screen.getAllByRole('button', { name: /, PETG$/ })).toHaveLength(6);
    expect(screen.queryByRole('button', { name: /, PLA$/ })).not.toBeInTheDocument();
  });

  it('says when nothing matches', async () => {
    const list = many(10).slice(1);
    const { user } = picker({ materials: list });
    await user.type(screen.getByRole('textbox', { name: 'Search materials' }), 'xyzzy');
    expect(screen.getByText('No material matches.')).toBeInTheDocument();
    expect(screen.getByText('0 of 10 match.')).toBeInTheDocument();
  });

  it('filters by type with chips, and a second press clears it', async () => {
    const { user } = picker({ materials: many(10) });
    const types = screen.getByRole('group', { name: 'Material type' });
    expect(within(types).getAllByRole('button').map((b) => b.textContent?.trim())).toEqual(['All', 'PETG', 'PLA']);
    await user.click(within(types).getByRole('button', { name: 'PETG' }));
    expect(screen.getAllByRole('button', { name: /^Filament/ }).every((b) => b.getAttribute('aria-label')?.endsWith('PETG'))).toBe(true);
    expect(pill('No preference')).toBeInTheDocument();
    expect(screen.getByText('6 of 11 match.')).toBeInTheDocument();
    await user.click(within(types).getByRole('button', { name: 'PETG' }));
    expect(screen.getAllByRole('button', { name: /, PLA$/ }).length).toBeGreaterThan(0);
    await user.click(within(types).getByRole('button', { name: 'PLA' }));
    await user.click(within(types).getByRole('button', { name: 'All' }));
    expect(screen.queryByText(/match\.$/)).not.toBeInTheDocument();
  });

  it('picks from a filtered list', async () => {
    const { user, onchange } = picker({ materials: many(30) });
    await user.type(screen.getByRole('textbox', { name: 'Search materials' }), 'filament 27');
    await user.click(pill('Filament 27 PLA, PLA'));
    expect(onchange).toHaveBeenLastCalledWith(['Filament 27 PLA']);
  });
});
