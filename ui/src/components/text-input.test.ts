import { render, screen } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';

import TextInputHarness from '../test/text-input-harness.svelte';

const value = () => screen.getByTestId('value').textContent;
const box = () => screen.getByRole('textbox', { name: 'Amount' });

describe('TextInput', () => {
  it('binds its text', async () => {
    const user = userEvent.setup();
    render(TextInputHarness, { props: { initial: 'Bracket' } });

    expect(box()).toHaveValue('Bracket');
    await user.clear(box());
    await user.type(box(), 'Hinge');

    expect(value()).toBe('"Hinge"');
  });

  it('draws an empty box for no value', () => {
    render(TextInputHarness, { props: {} });

    expect(box()).toHaveValue('');
    expect(box()).toHaveAttribute('placeholder', 'Type here');
  });

  it('keeps a number, and undefined for an empty box, as a number box', async () => {
    const user = userEvent.setup();
    render(TextInputHarness, { props: { initial: 3, asNumber: true } });

    const input = screen.getByRole('textbox', { name: 'Amount' });
    expect(input).toHaveValue('3');
    await user.clear(input);
    expect(value()).toBe('undefined');

    await user.type(input, '12');
    expect(value()).toBe('12');
  });

  it('passes on the input event', async () => {
    const user = userEvent.setup();
    const oninput = vi.fn();
    render(TextInputHarness, { props: { oninput } });

    await user.type(box(), 'ab');
    expect(oninput).toHaveBeenCalledTimes(2);
  });
});
