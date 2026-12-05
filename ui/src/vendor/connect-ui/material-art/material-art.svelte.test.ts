import { describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-svelte';

import { expectNoViolations } from '../../test/axe';
import MaterialArt from './material-art.svelte';
import type { MaterialArtProps } from './types';

const draw = async (props: MaterialArtProps = {}): Promise<HTMLElement> => {
  const { container } = await render(MaterialArt, {
    props: { class: 'size-24', ...props },
  });

  const art = container.querySelector<HTMLElement>(
    '[data-slot="material-art"]',
  );
  if (art === null) throw new Error('no art rendered');
  return art;
};

describe('MaterialArt', () => {
  it('draws a filament spool named by its kind', async () => {
    const art = await draw();

    expect(art.getAttribute('role')).toBe('img');
    expect(art.getAttribute('aria-label')).toBe('Filament');
    expect(art.dataset.kind).toBe('filament');
    expect(art.querySelectorAll('svg')).toHaveLength(2);
  });

  it('draws a resin bottle for an SLA material', async () => {
    const art = await draw({ materialClass: 'SLA' });

    expect(art.getAttribute('aria-label')).toBe('Resin');
    expect(art.dataset.kind).toBe('resin');
  });

  it('takes a name of its own', async () => {
    const art = await draw({ label: 'Prusament PLA Prusa Orange' });

    expect(art.getAttribute('aria-label')).toBe('Prusament PLA Prusa Orange');
  });

  it('paints its colour parts in the material colour', async () => {
    const art = await draw({ colorRgba: '#ff7041' });

    expect(art.style.getPropertyValue('--material-colour')).toBe('#ff7041');
    const painted = art.querySelector<SVGGElement>('svg g');
    expect(painted).not.toBeNull();
    expect(getComputedStyle(painted!).fill).toBe('rgb(255, 112, 65)');
  });

  it('falls back to the muted text colour without a colour', async () => {
    const art = await draw();

    expect(art.style.getPropertyValue('--material-colour')).toBe(
      'var(--muted-foreground)',
    );
  });

  it('keeps the dark outlines alone on a light surface', async () => {
    const art = await draw({ surface: 'light' });

    expect(art.querySelectorAll('svg')).toHaveLength(1);
  });

  it('hides its drawings from a screen reader and has no violations', async () => {
    const art = await draw({ colorRgba: '#007249ff' });

    for (const svg of art.querySelectorAll('svg')) {
      expect(svg.getAttribute('aria-hidden')).toBe('true');
    }
    await expectNoViolations(art);
  });
});
