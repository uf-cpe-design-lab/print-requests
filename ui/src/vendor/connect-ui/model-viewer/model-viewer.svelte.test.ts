import { afterEach, describe, expect, it, vi } from 'vitest';
import { userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';

import { expectNoViolations } from '../../test/axe';
import ModelViewer from './model-viewer.svelte';
import type { ModelViewerProps, ViewerMesh } from './types';

const CUBE: ViewerMesh = {
  vertices: [
    0, 0, 0, 20, 0, 0, 20, 20, 0, 0, 20, 0, 0, 0, 20, 20, 0, 20, 20, 20, 20, 0,
    20, 20,
  ],
  triangles: [
    0, 2, 1, 0, 3, 2, 4, 5, 6, 4, 6, 7, 0, 1, 5, 0, 5, 4, 1, 2, 6, 1, 6, 5, 2,
    3, 7, 2, 7, 6, 3, 0, 4, 3, 4, 7,
  ],
  parts: [{ triangles: 12 }],
};

const draw = async (
  props: Partial<ModelViewerProps> = {},
): Promise<HTMLElement> => {
  const { container } = await render(ModelViewer, {
    props: { label: 'Cube, 20 mm', class: 'h-40 w-40', ...props },
  });

  return container;
};

const box = (container: HTMLElement): HTMLElement | null =>
  container.querySelector<HTMLElement>('[role="application"]');

const message = (container: HTMLElement): string =>
  container
    .querySelector('[data-slot="model-viewer-message"]')
    ?.textContent.trim() ?? '';

describe('ModelViewer', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('draws the model in a box the keyboard reaches, named by the label', async () => {
    const container = await draw({ mesh: CUBE });

    const view = box(container);
    expect(view?.getAttribute('aria-label')).toBe('Cube, 20 mm');
    expect(view?.getAttribute('tabindex')).toBe('0');
    expect(container.querySelector('canvas')).not.toBeNull();
    await expectNoViolations(container);
  });

  it('turns and zooms from the keyboard, and offers to reset once it draws', async () => {
    const container = await draw({ mesh: CUBE });

    await vi.waitFor(() => {
      expect(
        container.querySelector('button[aria-label="Reset the view"]'),
      ).not.toBeNull();
    });
    box(container)?.focus();
    await userEvent.keyboard('{ArrowLeft}{ArrowUp}+-0');
    await userEvent.click(
      container.querySelector<HTMLButtonElement>(
        'button[aria-label="Reset the view"]',
      )!,
    );
    expect(box(container)).not.toBeNull();
  });

  it('stands a skeleton in the place of a model being read', async () => {
    const container = await draw({ loading: true });

    expect(container.querySelector('[data-slot="skeleton"]')).not.toBeNull();
    expect(box(container)).toBeNull();
  });

  it('says why a model cannot be shown', async () => {
    const container = await draw({ error: 'No preview for STEP files.' });

    expect(message(container)).toBe('No preview for STEP files.');
    expect(box(container)).toBeNull();
  });

  it('says so for a model with no faces', async () => {
    const container = await draw({
      mesh: { vertices: [], triangles: [], parts: [] },
    });

    expect(message(container)).toBe('The model has no faces to show.');
  });

  it('says so where the browser has no WebGL, and tells the page', async () => {
    // A browser without WebGL answers no context for it; a 2D canvas, which
    // the colour reader uses, still works.
    const flat = document
      .createElement('canvas')
      .getContext('2d', { willReadFrequently: true });
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation(((
      kind: string,
    ) =>
      kind === 'webgl'
        ? null
        : flat) as typeof HTMLCanvasElement.prototype.getContext);
    const onunavailable = vi.fn();

    const container = await draw({ mesh: CUBE, onunavailable });

    await vi.waitFor(() => {
      expect(onunavailable).toHaveBeenCalledOnce();
    });
    expect(message(container)).toBe(
      'This browser cannot show the model in 3D.',
    );
  });
});
