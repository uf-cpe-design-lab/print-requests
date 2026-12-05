import { render, screen } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';

import { choose, options as openOptions } from '../test/select';
import SelectControl from './SelectControl.svelte';

const options = [
  { value: '0.12', label: '0.12 mm (fine)' },
  { value: '0.15', label: '0.15 mm (standard)' },
  { value: '0.20', label: '0.20 mm (draft)' },
];

describe('SelectControl', () => {
  it('shows the placeholder until something is chosen', () => {
    render(SelectControl, { value: '', options, placeholder: 'Pick a layer height', onValueChange: () => {} });
    expect(screen.getByRole('combobox')).toHaveTextContent('Pick a layer height');
  });

  it('defaults the placeholder to "Choose…"', () => {
    render(SelectControl, { value: '', options, onValueChange: () => {} });
    expect(screen.getByRole('combobox')).toHaveTextContent('Choose…');
  });

  it('shows the label of the chosen value', () => {
    render(SelectControl, { value: '0.15', options, onValueChange: () => {} });
    expect(screen.getByRole('combobox')).toHaveTextContent('0.15 mm (standard)');
  });

  it('opens its options and reports the one picked', async () => {
    const user = userEvent.setup();
    const onValueChange = vi.fn();
    render(SelectControl, { value: '0.15', options, onValueChange });
    const trigger = screen.getByRole('combobox');
    await user.click(trigger);
    expect((await openOptions()).map((o) => o.textContent?.trim())).toEqual(options.map((o) => o.label));
    await user.keyboard('{Escape}');
    await choose(user, trigger, '0.20 mm (draft)');
    expect(onValueChange).toHaveBeenCalledWith('0.20');
  });

  it('puts the id, description and invalid flag a Field hands it on the trigger', () => {
    render(SelectControl, {
      id: 'layer',
      value: '',
      options,
      onValueChange: () => {},
      'aria-describedby': 'layer-help',
      'aria-invalid': true,
    });
    const trigger = screen.getByRole('combobox');
    expect(trigger).toHaveAttribute('id', 'layer');
    expect(trigger).toHaveAttribute('aria-describedby', 'layer-help');
    expect(trigger).toHaveAttribute('aria-invalid', 'true');
  });

  it('leaves the attributes off when a Field hands null', () => {
    render(SelectControl, { id: null, value: '', options, onValueChange: () => {}, 'aria-describedby': null, 'aria-invalid': null });
    const trigger = screen.getByRole('combobox');
    expect(trigger).not.toHaveAttribute('aria-describedby');
    expect(trigger).not.toHaveAttribute('aria-invalid');
  });
});
