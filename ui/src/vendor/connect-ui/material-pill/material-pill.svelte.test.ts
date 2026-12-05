import { render, waitFor } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';

import { expectNoViolations } from '../../../test/axe';
import MaterialPill from './material-pill.svelte';
import type { MaterialPillProps, PillMaterial } from './types';

// Ported from the library's browser-mode test to jsdom and Testing Library.

const ORANGE = {
  name: 'Prusament PLA Prusa Orange',
  colorName: 'Orange',
  colorRgba: '#fa6831',
  type: 'PLA',
};

const PHOTO = `data:image/svg+xml,${encodeURIComponent(
  '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 4 4"><rect width="4" height="4" fill="#fa6831"/></svg>',
)}`;

// A pill of a material; the entry with no material is drawn on its own.
type PillOfAMaterial = Extract<MaterialPillProps, { material: PillMaterial }>;

const draw = (props: Partial<PillOfAMaterial> = {}): HTMLElement => {
  const { container } = render(MaterialPill, {
    props: { material: ORANGE, ...props },
  });

  return container;
};

const pill = (container: HTMLElement): HTMLElement => {
  const found = container.querySelector<HTMLElement>('[data-slot="material-pill"]');
  if (found === null) throw new Error('no pill rendered');
  return found;
};

const photo = (): HTMLImageElement | null =>
  document.querySelector<HTMLImageElement>('[data-slot="material-swatch-photo"]');

describe('MaterialPill', () => {
  it('draws the swatch, the name and the type, and no control', async () => {
    const container = draw();

    expect(container.querySelector('[data-slot="material-swatch"]')?.getAttribute('aria-label')).toBe('Orange');
    expect(pill(container).textContent).toContain('Prusament PLA Prusa Orange');
    expect(pill(container).textContent).toContain('PLA');
    expect(container.querySelector('button')).toBeNull();
    expect(pill(container).hasAttribute('tabindex')).toBe(false);
    await expectNoViolations(container);
  });

  it('shows a label in place of the name', () => {
    const container = draw({
      label: 'No preference',
      swatch: false,
      material: { name: '*' },
    });

    expect(pill(container).textContent.trim()).toBe('No preference');
    expect(container.querySelector('[data-slot="material-swatch"]')).toBeNull();
  });

  it('is a toggle button named by its label, type and place', async () => {
    const user = userEvent.setup();
    const pick = vi.fn();
    const container = draw({ onclick: pick, order: 2, selected: true });
    const button = pill(container);

    expect(button.tagName).toBe('BUTTON');
    expect(button.getAttribute('aria-pressed')).toBe('true');
    expect(button.getAttribute('aria-label')).toBe('2. Prusament PLA Prusa Orange, PLA');
    // The order is drawn, and hidden from a screen reader the name already tells.
    const order = container.querySelector('[data-slot="material-pill-order"]');
    expect(order?.textContent).toBe('2');
    expect(order?.getAttribute('aria-hidden')).toBe('true');

    await user.click(button);
    expect(pick).toHaveBeenCalledOnce();
    await expectNoViolations(container);
  });

  it('reads as not pressed until it is selected', () => {
    const container = draw({ onclick: () => undefined });

    expect(pill(container).getAttribute('aria-pressed')).toBe('false');
  });

  it('does not press while disabled', async () => {
    const user = userEvent.setup({ pointerEventsCheck: 0 });
    const pick = vi.fn();
    const container = draw({ onclick: pick, disabled: true });

    expect((pill(container) as HTMLButtonElement).disabled).toBe(true);
    await user.click(pill(container));
    expect(pick).not.toHaveBeenCalled();
  });

  it('opens the photo when the whole pill takes the keyboard focus', async () => {
    const user = userEvent.setup();
    const container = draw({ photo: PHOTO, onclick: () => undefined });

    expect(photo()).toBeNull();
    // The swatch inside takes no focus of its own: one tab reaches the pill.
    expect(container.querySelector('[data-slot="material-swatch"]')?.hasAttribute('tabindex')).toBe(false);

    await user.tab();

    expect(document.activeElement).toBe(pill(container));
    await waitFor(() => expect(photo()).not.toBeNull());
    expect(photo()!.getAttribute('alt')).toBe('Photo of Prusament PLA Prusa Orange');

    await user.keyboard('{Escape}');
    await waitFor(() => expect(photo()).toBeNull());
  });

  it('lets a static pill with a photo take the focus, as a named group', async () => {
    const user = userEvent.setup();
    const container = draw({ photo: PHOTO });

    expect(pill(container).getAttribute('role')).toBe('group');
    expect(pill(container).getAttribute('aria-label')).toBe('Prusament PLA Prusa Orange, PLA');

    await user.tab();
    expect(document.activeElement).toBe(pill(container));
    await waitFor(() => expect(photo()).not.toBeNull());
    await expectNoViolations(container);
  });

  it('opens the photo on hover of the pill, not only of its swatch', async () => {
    const user = userEvent.setup();
    const container = draw({ photo: PHOTO, onclick: () => undefined });

    await user.hover(container.querySelector('[data-slot="material-pill-label"]')!);
    await waitFor(() => expect(photo()).not.toBeNull());
  });

  it('still presses with a photo, running the tooltip and the pill', async () => {
    const user = userEvent.setup();
    const pick = vi.fn();
    const container = draw({ photo: PHOTO, onclick: pick });

    await user.click(pill(container));
    expect(pick).toHaveBeenCalledOnce();
  });

  it("draws a badge's corners by default and round ends on request", () => {
    const badge = draw();
    expect(pill(badge).classList.contains('rounded-badge')).toBe(true);

    const round = draw({ shape: 'round' });
    expect(pill(round).classList.contains('rounded-full')).toBe(true);
    expect(pill(round).classList.contains('rounded-badge')).toBe(false);
  });

  it('needs no material for an entry with no swatch', async () => {
    const { container } = render(MaterialPill, {
      props: { swatch: false, label: 'No preference' },
    });

    expect(pill(container).textContent.trim()).toBe('No preference');
    expect(container.querySelector('[data-slot="material-swatch"]')).toBeNull();
    await expectNoViolations(container);
  });

  it('draws its own element through a child snippet', async () => {
    const { createRawSnippet } = await import('svelte');
    const child = createRawSnippet<[{ props: Record<string, unknown> }]>((args) => ({
      render: () => `<a href="/materials/orange" aria-label="${String(args().props['aria-label'])}" data-slot="material-pill">link</a>`,
    }));
    const { container } = render(MaterialPill, {
      props: { material: ORANGE, child: child as unknown as PillOfAMaterial['child'] },
    });

    const link = pill(container);
    expect(link.tagName).toBe('A');
    expect(link.getAttribute('aria-label')).toBe('Prusament PLA Prusa Orange, PLA');
  });

  it('draws the material in its colour when the photo fails to load', async () => {
    const user = userEvent.setup();
    const container = draw({ photo: 'data:image/png;base64,broken' });

    await user.hover(pill(container));
    await waitFor(() => expect(photo()).not.toBeNull());
    photo()!.dispatchEvent(new Event('error'));

    await waitFor(() => expect(document.querySelector('[data-slot="material-swatch-no-photo"]')).not.toBeNull());
    expect(photo()).toBeNull();
    expect(
      document.querySelector('[data-slot="material-swatch-art"] [data-slot="material-art"]')?.getAttribute('aria-label'),
    ).toBe('Prusament PLA Prusa Orange');
  });
});
