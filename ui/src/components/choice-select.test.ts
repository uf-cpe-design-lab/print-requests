import { render, screen, waitFor } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';

import { choose, openSelect, optionLabels, selectOption, selectSurface } from '../test/ui';
import ChoiceSelect from './choice-select.svelte';

const ITEMS = [
  { value: 'mk4s', label: 'MK4S' },
  { value: 'xl', label: 'XL' },
  { value: 'mini', label: 'MINI+', disabled: true },
];

describe('ChoiceSelect', () => {
  it('names the trigger by its label and shows the chosen label', () => {
    render(ChoiceSelect, { props: { value: 'xl', items: ITEMS, label: 'Printer model', onchange: () => undefined } });

    const trigger = screen.getByRole('combobox', { name: 'Printer model' });
    expect(trigger).toHaveTextContent('XL');
    expect(trigger).toHaveAttribute('aria-expanded', 'false');
  });

  it('shows the placeholder while nothing is chosen', () => {
    render(ChoiceSelect, { props: { value: '', items: ITEMS, label: 'Printer model', onchange: () => undefined } });
    expect(screen.getByRole('combobox', { name: 'Printer model' })).toHaveTextContent('Choose…');
  });

  it('takes a placeholder of its own', () => {
    render(ChoiceSelect, {
      props: { value: '', items: ITEMS, label: 'Printer model', placeholder: 'Any printer', onchange: () => undefined },
    });
    expect(screen.getByRole('combobox', { name: 'Printer model' })).toHaveTextContent('Any printer');
  });

  it('lists the items in order and reports the one picked', async () => {
    const user = userEvent.setup();
    const onchange = vi.fn();
    render(ChoiceSelect, { props: { value: 'mk4s', items: ITEMS, label: 'Printer model', onchange } });

    await openSelect(user, 'Printer model');
    expect(optionLabels()).toEqual(['MK4S', 'XL', 'MINI+']);
    expect(selectOption('MINI+')).toHaveAttribute('data-disabled');
    await user.click(selectOption('XL')!);
    await waitFor(() => expect(selectSurface()).toBeNull());

    expect(onchange).toHaveBeenCalledWith('xl');
  });

  it('does not report a disabled item', async () => {
    const user = userEvent.setup({ pointerEventsCheck: 0 });
    const onchange = vi.fn();
    render(ChoiceSelect, { props: { value: 'mk4s', items: ITEMS, label: 'Printer model', onchange } });

    await openSelect(user, 'Printer model');
    await user.click(selectOption('MINI+')!);
    expect(onchange).not.toHaveBeenCalled();
  });

  it('picks with the helper the page tests use', async () => {
    const user = userEvent.setup();
    const onchange = vi.fn();
    render(ChoiceSelect, { props: { value: 'mk4s', items: ITEMS, label: 'Printer model', onchange } });

    await choose(user, 'Printer model', 'XL');
    expect(onchange).toHaveBeenCalledWith('xl');
  });

  it('can be disabled', () => {
    render(ChoiceSelect, { props: { value: 'mk4s', items: ITEMS, label: 'Printer model', disabled: true, onchange: () => undefined } });
    expect(screen.getByRole('combobox', { name: 'Printer model' })).toBeDisabled();
  });
});
