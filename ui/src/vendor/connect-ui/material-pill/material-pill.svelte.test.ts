import { describe, expect, it, vi } from 'vitest';
import { userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import { expectNoViolations } from '../../test/axe';
import MaterialPill from './material-pill.svelte';
import type { MaterialPillProps, PillMaterial } from './types';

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

const draw = async (
  props: Partial<PillOfAMaterial> = {},
): Promise<HTMLElement> => {
  const { container } = await render(MaterialPill, {
    props: { material: ORANGE, ...props },
  });

  return container;
};

const pill = (container: HTMLElement): HTMLElement => {
  const found = container.querySelector<HTMLElement>(
    '[data-slot="material-pill"]',
  );
  if (found === null) throw new Error('no pill rendered');
  return found;
};

const photo = (): HTMLImageElement | null =>
  document.querySelector<HTMLImageElement>(
    '[data-slot="material-swatch-photo"]',
  );

describe('MaterialPill', () => {
  it('draws the swatch, the name and the type, and no control', async () => {
    const container = await draw();

    expect(
      container
        .querySelector('[data-slot="material-swatch"]')
        ?.getAttribute('aria-label'),
    ).toBe('Orange');
    expect(pill(container).textContent).toContain('Prusament PLA Prusa Orange');
    expect(pill(container).textContent).toContain('PLA');
    expect(container.querySelector('button')).toBeNull();
    expect(pill(container).hasAttribute('tabindex')).toBe(false);
    await expectNoViolations(container);
  });

  it('shows a label in place of the name', async () => {
    const container = await draw({
      label: 'No preference',
      swatch: false,
      material: { name: '*' },
    });

    expect(pill(container).textContent.trim()).toBe('No preference');
    expect(container.querySelector('[data-slot="material-swatch"]')).toBeNull();
  });

  it('is a toggle button named by its label, type and place', async () => {
    const pick = vi.fn();
    const container = await draw({ onclick: pick, order: 2, selected: true });
    const button = pill(container);

    expect(button.tagName).toBe('BUTTON');
    expect(button.getAttribute('aria-pressed')).toBe('true');
    expect(button.getAttribute('aria-label')).toBe(
      '2. Prusament PLA Prusa Orange, PLA',
    );

    await userEvent.click(button);
    expect(pick).toHaveBeenCalledOnce();
    await expectNoViolations(container);
  });

  it('does not press while disabled', async () => {
    const pick = vi.fn();
    const container = await draw({ onclick: pick, disabled: true });

    expect((pill(container) as HTMLButtonElement).disabled).toBe(true);
    await userEvent.click(pill(container), { force: true });
    expect(pick).not.toHaveBeenCalled();
  });

  it('opens the photo when the whole pill takes the keyboard focus', async () => {
    const container = await draw({ photo: PHOTO, onclick: () => undefined });

    expect(photo()).toBeNull();
    // The swatch inside takes no focus of its own: one tab reaches the pill.
    expect(
      container
        .querySelector('[data-slot="material-swatch"]')
        ?.hasAttribute('tabindex'),
    ).toBe(false);

    await userEvent.tab();

    expect(document.activeElement).toBe(pill(container));
    await expect.poll(photo).not.toBeNull();
    expect(photo()!.getAttribute('alt')).toBe(
      'Photo of Prusament PLA Prusa Orange',
    );

    await userEvent.keyboard('{Escape}');
    await expect.poll(photo).toBeNull();
  });

  it('lets a static pill with a photo take the focus, as a named group', async () => {
    const container = await draw({ photo: PHOTO });

    expect(pill(container).getAttribute('role')).toBe('group');
    expect(pill(container).getAttribute('aria-label')).toBe(
      'Prusament PLA Prusa Orange, PLA',
    );

    await userEvent.tab();
    expect(document.activeElement).toBe(pill(container));
    await expect.poll(photo).not.toBeNull();
    await expectNoViolations(container);
  });

  it('opens the photo on hover of the pill, not only of its swatch', async () => {
    const container = await draw({ photo: PHOTO, onclick: () => undefined });

    await userEvent.hover(
      container.querySelector('[data-slot="material-pill-label"]')!,
    );
    await expect.poll(photo).not.toBeNull();
  });

  it("draws a badge's corners by default and round ends on request", async () => {
    const badge = await draw();
    expect(pill(badge).classList.contains('rounded-badge')).toBe(true);

    const round = await draw({ shape: 'round' });
    expect(pill(round).classList.contains('rounded-full')).toBe(true);
    expect(pill(round).classList.contains('rounded-badge')).toBe(false);
  });

  it('needs no material for an entry with no swatch', async () => {
    const { container } = await render(MaterialPill, {
      props: { swatch: false, label: 'No preference' },
    });

    expect(pill(container).textContent.trim()).toBe('No preference');
    expect(container.querySelector('[data-slot="material-swatch"]')).toBeNull();
    await expectNoViolations(container);
  });

  it('draws the material in its colour when the photo fails to load', async () => {
    const container = await draw({ photo: 'data:image/png;base64,broken' });

    await userEvent.hover(pill(container));
    photo()?.dispatchEvent(new Event('error'));

    await expect
      .poll(() =>
        document.querySelector('[data-slot="material-swatch-no-photo"]'),
      )
      .not.toBeNull();
    expect(photo()).toBeNull();
    expect(
      document
        .querySelector(
          '[data-slot="material-swatch-art"] [data-slot="material-art"]',
        )
        ?.getAttribute('aria-label'),
    ).toBe('Prusament PLA Prusa Orange');
  });
});
