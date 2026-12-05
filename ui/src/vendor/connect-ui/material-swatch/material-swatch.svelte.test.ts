import { describe, expect, it } from 'vitest';
import { userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import { expectNoViolations } from '../../test/axe';
import MaterialSwatch from './material-swatch.svelte';
import type { MaterialSwatchProps } from './types';

const draw = async (
  props: Partial<MaterialSwatchProps> = {},
): Promise<HTMLElement> => {
  const { container } = await render(MaterialSwatch, {
    props: {
      material: { name: 'PLA Night Black' },
      class: 'size-10',
      ...props,
    },
  });

  return container;
};

const swatch = (container: HTMLElement): HTMLElement => {
  const found = container.querySelector<HTMLElement>(
    '[data-slot="material-swatch"]',
  );
  if (found === null) throw new Error('no swatch rendered');
  return found;
};

describe('MaterialSwatch', () => {
  it('fills the box with the colour and names it', async () => {
    const container = await draw({
      material: {
        name: 'PETG Slate',
        colorName: 'Slate',
        colorRgba: 'rgb(107, 111, 115)',
      },
    });

    expect(swatch(container).getAttribute('role')).toBe('img');
    expect(swatch(container).getAttribute('aria-label')).toBe('Slate');
    expect(getComputedStyle(swatch(container)).backgroundColor).toBe(
      'rgb(107, 111, 115)',
    );
    await expectNoViolations(container);
  });

  it('names a colour with no name of its own in words', async () => {
    const container = await draw({
      material: { name: 'Generic PLA', colorRgba: '#6b6f73' },
    });

    expect(swatch(container).getAttribute('aria-label')).toBe(
      'Filament colour',
    );
  });

  it('says so, rather than drawing a plausible grey, when it knows nothing', async () => {
    const container = await draw({ material: { name: 'Generic ABS' } });

    expect(swatch(container).getAttribute('aria-label')).toBe(
      'No colour recorded',
    );
    expect(swatch(container).classList.contains('border-dashed')).toBe(true);
    await expectNoViolations(container);
  });

  it('renders no control, so it may sit inside a row link', async () => {
    const container = await draw({
      material: { name: 'PLA', colorRgba: '#1b1b1f' },
    });

    expect(container.querySelector('button')).toBeNull();
  });

  describe('with a photo', () => {
    const PHOTO = `data:image/svg+xml,${encodeURIComponent(
      '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 4 4"><rect width="4" height="4" fill="#fa6831"/></svg>',
    )}`;

    const photo = (): HTMLImageElement | null =>
      document.querySelector<HTMLImageElement>(
        '[data-slot="material-swatch-photo"]',
      );

    it('shows the photo while the swatch has the focus, and keeps its name', async () => {
      const container = await draw({
        material: {
          name: 'PLA Prusa Orange',
          colorName: 'Orange',
          colorRgba: '#fa6831',
        },
        photo: PHOTO,
      });

      expect(swatch(container).getAttribute('role')).toBe('img');
      expect(swatch(container).getAttribute('aria-label')).toBe('Orange');
      expect(photo()).toBeNull();

      await userEvent.tab();

      expect(document.activeElement).toBe(swatch(container));
      await expect.poll(photo).not.toBeNull();
      expect(photo()!.getAttribute('src')).toBe(PHOTO);
      expect(photo()!.getAttribute('alt')).toBe('Photo of PLA Prusa Orange');
      await expectNoViolations(container);

      await userEvent.keyboard('{Escape}');
      await expect.poll(photo).toBeNull();
    });

    it('takes no focus of its own when told it sits inside a control', async () => {
      const container = await draw({
        material: { name: 'PLA', colorRgba: '#1b1b1f' },
        photo: PHOTO,
        focusable: false,
      });

      expect(swatch(container).getAttribute('tabindex')).toBe('-1');
      expect(container.querySelector('button')).toBeNull();
    });

    it('opens on hover even when it takes no focus', async () => {
      const container = await draw({
        material: { name: 'PLA', colorRgba: '#1b1b1f' },
        photo: PHOTO,
        focusable: false,
      });

      await userEvent.hover(swatch(container));
      await expect.poll(photo).not.toBeNull();
    });

    it('shows a spool in the colour and says so when the photo fails', async () => {
      const container = await draw({
        material: {
          name: 'BioFusion Cherry Red',
          colorName: 'Cherry red',
          colorRgba: '#9b111e',
        },
        photo: 'data:image/png;base64,broken',
      });

      await userEvent.tab();

      // The address cannot load, so the browser fails it on its own; an
      // image still in place is failed by hand.
      photo()?.dispatchEvent(new Event('error'));

      const noPhoto = (): Element | null =>
        document.querySelector('[data-slot="material-swatch-no-photo"]');
      await expect.poll(noPhoto).not.toBeNull();
      expect(noPhoto()!.textContent.trim()).toBe('No photo');
      expect(photo()).toBeNull();

      const art = document.querySelector<HTMLElement>(
        '[data-slot="material-swatch-art"] [data-slot="material-art"]',
      );
      expect(art?.getAttribute('role')).toBe('img');
      expect(art?.getAttribute('aria-label')).toBe('BioFusion Cherry Red');
      expect(art?.style.getPropertyValue('--material-colour')).toBe('#9b111e');
      expect(
        art
          ?.closest('[data-slot="material-swatch-art"]')
          ?.hasAttribute('aria-hidden'),
      ).toBe(false);
      await expectNoViolations(container);
    });

    it('is not focusable without a photo', async () => {
      const container = await draw({
        material: { name: 'PLA', colorRgba: '#1b1b1f' },
      });

      expect(swatch(container).hasAttribute('tabindex')).toBe(false);
    });
  });
});
