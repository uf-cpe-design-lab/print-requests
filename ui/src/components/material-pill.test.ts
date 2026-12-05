import { render, screen } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { choice } from '../test/fixtures';
import { holdFakeApi, NAMESPACE, ORIGIN } from '../test/fake-api';
import MaterialPill from './material-pill.svelte';

const pill = (container: HTMLElement) => container.querySelector<HTMLElement>('[data-slot="material-pill"]')!;

describe('MaterialPill (the module’s)', () => {
  beforeEach(() => {
    holdFakeApi();
  });

  it('draws a kept name with its colour and type', () => {
    const { container } = render(MaterialPill, { props: { name: 'PLA Orange', choice: choice() } });

    expect(pill(container)).toHaveTextContent('PLA Orange');
    expect(pill(container)).toHaveTextContent('PLA');
    const swatch = container.querySelector<HTMLElement>('[data-slot="material-swatch"]')!;
    expect(swatch.style.backgroundColor).not.toBe('');
    expect(container.querySelector('button')).toBeNull();
  });

  it('draws a material the catalogue does not know with no colour', () => {
    const { container } = render(MaterialPill, { props: { name: 'Mystery filament' } });

    expect(pill(container)).toHaveTextContent('Mystery filament');
    expect(container.querySelector('[data-slot="material-swatch"]')).toHaveAttribute('aria-label', 'No colour recorded');
  });

  it('draws the label the Materials extension gives', () => {
    const { container } = render(MaterialPill, {
      props: { name: 'pla-orange', choice: choice({ name: 'pla-orange', label: 'Prusament PLA Orange' }) },
    });

    expect(pill(container)).toHaveTextContent('Prusament PLA Orange');
    expect(pill(container)).not.toHaveTextContent('pla-orange');
  });

  it('reads the * key as No preference, with no swatch', () => {
    const { container } = render(MaterialPill, { props: { name: '*' } });

    expect(pill(container).textContent.trim()).toBe('No preference');
    expect(container.querySelector('[data-slot="material-swatch"]')).toBeNull();
  });

  it('shows the catalogue photo this module serves', async () => {
    const user = userEvent.setup();
    const { container } = render(MaterialPill, {
      props: { name: 'PLA Orange', choice: choice({ id: 'uuid 1', photo: true }) },
    });

    expect(pill(container)).toHaveAttribute('role', 'group');
    await user.hover(pill(container));
    const img = await screen.findByRole('img', { name: 'Photo of PLA Orange' });
    expect(img).toHaveAttribute('src', `${ORIGIN}/api/v1/modules/${NAMESPACE}/materials/images/uuid%201`);
  });

  it('shows no photo for a material without one or without an id', () => {
    const noPhoto = render(MaterialPill, { props: { name: 'PLA Orange', choice: choice({ id: 'm1', photo: false }) } });
    expect(pill(noPhoto.container)).not.toHaveAttribute('role');
    const noId = render(MaterialPill, { props: { name: 'PLA Orange', choice: choice({ photo: true }) } });
    expect(pill(noId.container)).not.toHaveAttribute('role');
  });

  it('is a toggle with its place in the order when pressed', async () => {
    const user = userEvent.setup();
    const onclick = vi.fn();
    render(MaterialPill, { props: { name: 'PLA Orange', choice: choice(), order: 1, selected: true, onclick } });

    const button = screen.getByRole('button', { name: '1. PLA Orange, PLA' });
    expect(button).toHaveAttribute('aria-pressed', 'true');
    await user.click(button);
    expect(onclick).toHaveBeenCalledOnce();
  });

  it('can be disabled', () => {
    render(MaterialPill, { props: { name: 'PLA Orange', disabled: true, onclick: () => undefined } });

    expect(screen.getByRole('button', { name: 'PLA Orange' })).toBeDisabled();
  });
});
