import { render } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';

import { expectNoViolations } from '../../../test/axe';
import MaterialArt from './material-art.svelte';
import type { MaterialArtProps } from './types';

// Ported from the library's browser-mode test to jsdom. jsdom computes no
// styles from a stylesheet, so the colour check reads the inline fill each
// coloured group takes from --material-colour, rather than the painted rgb().

const draw = (props: MaterialArtProps = {}): HTMLElement => {
  const { container } = render(MaterialArt, {
    props: { class: 'size-24', ...props },
  });

  const art = container.querySelector<HTMLElement>('[data-slot="material-art"]');
  if (art === null) throw new Error('no art rendered');
  return art;
};

describe('MaterialArt', () => {
  it('draws a filament spool named by its kind', () => {
    const art = draw();

    expect(art.getAttribute('role')).toBe('img');
    expect(art.getAttribute('aria-label')).toBe('Filament');
    expect(art.dataset.kind).toBe('filament');
    expect(art.querySelectorAll('svg')).toHaveLength(2);
  });

  it('draws a resin bottle for an SLA material', () => {
    const art = draw({ materialClass: 'SLA' });

    expect(art.getAttribute('aria-label')).toBe('Resin');
    expect(art.dataset.kind).toBe('resin');
  });

  it('takes a name of its own', () => {
    const art = draw({ label: 'Prusament PLA Prusa Orange' });

    expect(art.getAttribute('aria-label')).toBe('Prusament PLA Prusa Orange');
  });

  it('paints its colour parts in the material colour', () => {
    const art = draw({ colorRgba: '#ff7041' });

    expect(art.style.getPropertyValue('--material-colour')).toBe('#ff7041');
    const painted = art.querySelector<SVGGElement>('svg g');
    expect(painted).not.toBeNull();
    // Every drawing paints its coloured group from the custom property.
    for (const group of art.querySelectorAll<SVGGElement>('svg > g')) {
      expect(group.getAttribute('style')).toContain('fill:var(--material-colour)');
    }
  });

  it('paints a resin bottle from the same colour', () => {
    const art = draw({ materialClass: 'SLA', colorRgba: '#00a1e0' });

    expect(art.style.getPropertyValue('--material-colour')).toBe('#00a1e0');
    expect(art.querySelector('svg [style*="--material-colour"]')).not.toBeNull();
  });

  it('falls back to the muted text colour without a colour', () => {
    const art = draw();

    expect(art.style.getPropertyValue('--material-colour')).toBe('var(--muted-foreground)');
  });

  it('keeps the dark outlines alone on a light surface', () => {
    const art = draw({ surface: 'light' });

    expect(art.querySelectorAll('svg')).toHaveLength(1);
    // The one drawing left shows in both themes.
    expect(art.querySelector('.dark\\:hidden')).toBeNull();
  });

  it('shows one drawing a theme on the theme surface', () => {
    const art = draw();

    expect(art.querySelector('.dark\\:hidden')).not.toBeNull();
    expect(art.querySelector('.dark\\:block')).not.toBeNull();
  });

  it('passes the caller its class', () => {
    const art = draw({ class: 'size-12' });

    expect(art.classList.contains('size-12')).toBe(true);
  });

  it('hides its drawings from a screen reader and has no violations', async () => {
    const art = draw({ colorRgba: '#007249ff' });

    for (const svg of art.querySelectorAll('svg')) {
      expect(svg.getAttribute('aria-hidden')).toBe('true');
    }
    await expectNoViolations(art);
  });
});
