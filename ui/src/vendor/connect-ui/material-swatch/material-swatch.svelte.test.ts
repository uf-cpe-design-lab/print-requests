import { render, waitFor } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';

import { expectNoViolations } from '../../../test/axe';
import MaterialSwatch from './material-swatch.svelte';
import type { MaterialSwatchProps } from './types';

// Ported from the library's browser-mode test to jsdom and Testing Library.
// jsdom loads no images, so a photo stays loading until the test fires its
// load or error event by hand.

const draw = (props: Partial<MaterialSwatchProps> = {}): HTMLElement => {
  const { container } = render(MaterialSwatch, {
    props: {
      material: { name: 'PLA Night Black' },
      class: 'size-10',
      ...props,
    },
  });

  return container;
};

const swatch = (container: HTMLElement): HTMLElement => {
  const found = container.querySelector<HTMLElement>('[data-slot="material-swatch"]');
  if (found === null) throw new Error('no swatch rendered');
  return found;
};

describe('MaterialSwatch', () => {
  it('fills the box with the colour and names it', async () => {
    const container = draw({
      material: {
        name: 'PETG Slate',
        colorName: 'Slate',
        colorRgba: 'rgb(107, 111, 115)',
      },
    });

    expect(swatch(container).getAttribute('role')).toBe('img');
    expect(swatch(container).getAttribute('aria-label')).toBe('Slate');
    expect(swatch(container).getAttribute('title')).toBe('Slate');
    expect(getComputedStyle(swatch(container)).backgroundColor).toBe('rgb(107, 111, 115)');
    await expectNoViolations(container);
  });

  it('names a colour with no name of its own in words', () => {
    const container = draw({
      material: { name: 'Generic PLA', colorRgba: '#6b6f73' },
    });

    expect(swatch(container).getAttribute('aria-label')).toBe('Filament colour');
  });

  it('says so, rather than drawing a plausible grey, when it knows nothing', async () => {
    const container = draw({ material: { name: 'Generic ABS' } });

    expect(swatch(container).getAttribute('aria-label')).toBe('No colour recorded');
    expect(swatch(container).classList.contains('border-dashed')).toBe(true);
    expect(swatch(container).getAttribute('style')).toBeNull();
    await expectNoViolations(container);
  });

  it('renders no control, so it may sit inside a row link', () => {
    const container = draw({
      material: { name: 'PLA', colorRgba: '#1b1b1f' },
    });

    expect(container.querySelector('button')).toBeNull();
  });

  describe('with a photo', () => {
    const PHOTO = `data:image/svg+xml,${encodeURIComponent(
      '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 4 4"><rect width="4" height="4" fill="#fa6831"/></svg>',
    )}`;

    const photo = (): HTMLImageElement | null =>
      document.querySelector<HTMLImageElement>('[data-slot="material-swatch-photo"]');

    it('shows the photo while the swatch has the focus, and keeps its name', async () => {
      const user = userEvent.setup();
      const container = draw({
        material: {
          name: 'PLA Prusa Orange',
          colorName: 'Orange',
          colorRgba: '#fa6831',
        },
        photo: PHOTO,
      });

      expect(swatch(container).getAttribute('role')).toBe('img');
      expect(swatch(container).getAttribute('aria-label')).toBe('Orange');
      // The tooltip names the photo, so the box carries no title of its own.
      expect(swatch(container).hasAttribute('title')).toBe(false);
      expect(photo()).toBeNull();

      await user.tab();

      expect(document.activeElement).toBe(swatch(container));
      await waitFor(() => expect(photo()).not.toBeNull());
      expect(photo()!.getAttribute('src')).toBe(PHOTO);
      expect(photo()!.getAttribute('alt')).toBe('Photo of PLA Prusa Orange');
      await expectNoViolations(container);

      await user.keyboard('{Escape}');
      await waitFor(() => expect(photo()).toBeNull());
    });

    it('draws the material while the photo loads, hidden from a screen reader', async () => {
      const user = userEvent.setup();
      draw({
        material: { name: 'PLA Prusa Orange', colorRgba: '#fa6831' },
        photo: PHOTO,
      });

      await user.tab();
      await waitFor(() => expect(photo()).not.toBeNull());

      const art = document.querySelector('[data-slot="material-swatch-art"]');
      expect(art).not.toBeNull();
      expect(art!.getAttribute('aria-hidden')).toBe('true');
      expect(document.querySelector('[data-slot="material-swatch-no-photo"]')).toBeNull();

      // Once the photo is in, the drawing makes way for it.
      photo()!.dispatchEvent(new Event('load'));
      await waitFor(() => expect(document.querySelector('[data-slot="material-swatch-art"]')).toBeNull());
      expect(photo()!.classList.contains('opacity-0')).toBe(false);
    });

    it('takes no focus of its own when told it sits inside a control', () => {
      const container = draw({
        material: { name: 'PLA', colorRgba: '#1b1b1f' },
        photo: PHOTO,
        focusable: false,
      });

      expect(swatch(container).getAttribute('tabindex')).toBe('-1');
      expect(container.querySelector('button')).toBeNull();
    });

    it('opens on hover even when it takes no focus', async () => {
      const user = userEvent.setup();
      const container = draw({
        material: { name: 'PLA', colorRgba: '#1b1b1f' },
        photo: PHOTO,
        focusable: false,
      });

      await user.hover(swatch(container));
      await waitFor(() => expect(photo()).not.toBeNull());
    });

    it('shows a spool in the colour and says so when the photo fails', async () => {
      const user = userEvent.setup();
      const container = draw({
        material: {
          name: 'BioFusion Cherry Red',
          colorName: 'Cherry red',
          colorRgba: '#9b111e',
        },
        photo: 'data:image/png;base64,broken',
      });

      await user.tab();
      await waitFor(() => expect(photo()).not.toBeNull());

      // jsdom loads no image, so the failure is fired by hand.
      photo()!.dispatchEvent(new Event('error'));

      const noPhoto = (): Element | null => document.querySelector('[data-slot="material-swatch-no-photo"]');
      await waitFor(() => expect(noPhoto()).not.toBeNull());
      expect(noPhoto()!.textContent.trim()).toBe('No photo');
      expect(photo()).toBeNull();

      const art = document.querySelector<HTMLElement>('[data-slot="material-swatch-art"] [data-slot="material-art"]');
      expect(art?.getAttribute('role')).toBe('img');
      expect(art?.getAttribute('aria-label')).toBe('BioFusion Cherry Red');
      expect(art?.style.getPropertyValue('--material-colour')).toBe('#9b111e');
      expect(art?.closest('[data-slot="material-swatch-art"]')?.hasAttribute('aria-hidden')).toBe(false);
      await expectNoViolations(container);
    });

    it('is not focusable without a photo', () => {
      const container = draw({
        material: { name: 'PLA', colorRgba: '#1b1b1f' },
      });

      expect(swatch(container).hasAttribute('tabindex')).toBe(false);
    });
  });
});
