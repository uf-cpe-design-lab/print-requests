import { render, screen, waitFor } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { expectNoViolations } from '../../../test/axe';
import ModelViewer from './model-viewer.svelte';
import type { ModelViewerProps, ViewerMesh } from './types';
import type { Viewer } from './viewer';

// Ported from the library's browser-mode test to jsdom. jsdom has no WebGL,
// so the WebGL module the component imports on first draw is replaced by a
// fake: these tests hold the component's wiring (the box, the keys, the reset
// button, the fallback and the loading state), not the drawing itself.

const viewerModule = vi.hoisted(() => ({
  createViewer: vi.fn(),
  rgbOf: vi.fn((colour: string): [number, number, number] | undefined =>
    colour === '#ff0000' ? [1, 0, 0] : undefined,
  ),
  liftDark: vi.fn((colour: readonly [number, number, number]) => colour),
}));

vi.mock('./viewer', () => viewerModule);

const CUBE: ViewerMesh = {
  vertices: [0, 0, 0, 20, 0, 0, 20, 20, 0, 0, 20, 0, 0, 0, 20, 20, 0, 20, 20, 20, 20, 0, 20, 20],
  triangles: [
    0, 2, 1, 0, 3, 2, 4, 5, 6, 4, 6, 7, 0, 1, 5, 0, 5, 4, 1, 2, 6, 1, 6, 5, 2, 3, 7, 2, 7, 6, 3, 0, 4, 3, 4, 7,
  ],
  parts: [{ triangles: 12 }],
};

const fakeViewer = () => ({
  turn: vi.fn<Viewer['turn']>(),
  zoom: vi.fn<Viewer['zoom']>(),
  reset: vi.fn<Viewer['reset']>(),
  resize: vi.fn<Viewer['resize']>(),
  destroy: vi.fn<Viewer['destroy']>(),
});

const draw = (props: Partial<ModelViewerProps> = {}) =>
  render(ModelViewer, {
    props: { label: 'Cube, 20 mm', class: 'h-40 w-40', ...props },
  });

const box = (container: HTMLElement): HTMLElement | null =>
  container.querySelector<HTMLElement>('[role="application"]');

const message = (container: HTMLElement): string =>
  container.querySelector('[data-slot="model-viewer-message"]')?.textContent.trim() ?? '';

const resetButton = () => screen.queryByRole('button', { name: 'Reset the view' });

describe('ModelViewer', () => {
  let viewer: ReturnType<typeof fakeViewer>;

  beforeEach(() => {
    viewer = fakeViewer();
    viewerModule.createViewer.mockReset().mockReturnValue(viewer);
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('draws the model in a box the keyboard reaches, named by the label', async () => {
    const { container } = draw({ mesh: CUBE });

    const view = box(container);
    expect(view?.getAttribute('aria-label')).toBe('Cube, 20 mm');
    expect(view?.getAttribute('aria-roledescription')).toBe('3D view');
    expect(view?.getAttribute('title')).toBe('Drag to turn, scroll or pinch to zoom.');
    expect(view?.getAttribute('tabindex')).toBe('0');
    const canvas = container.querySelector('canvas');
    expect(canvas).not.toBeNull();
    expect(canvas?.getAttribute('aria-hidden')).toBe('true');
    await expectNoViolations(container);
  });

  it('hands the viewer the model, its parts and their colour', async () => {
    const { container } = draw({ mesh: CUBE, colour: '#ff0000' });

    await waitFor(() => expect(viewerModule.createViewer).toHaveBeenCalledOnce());
    const [canvas, mesh] = viewerModule.createViewer.mock.calls[0]!;
    expect(canvas).toBe(container.querySelector('canvas'));
    expect(mesh).toEqual({
      vertices: CUBE.vertices,
      triangles: CUBE.triangles,
      parts: [{ triangles: 12, colour: [1, 0, 0] }],
    });
    // A dark colour is lifted toward grey before it reaches the viewer.
    expect(viewerModule.liftDark).toHaveBeenCalledWith([1, 0, 0]);
  });

  it('draws a model without parts as one part, in the fallback grey', async () => {
    draw({ mesh: { ...CUBE, parts: [] } });

    await waitFor(() => expect(viewerModule.createViewer).toHaveBeenCalledOnce());
    expect(viewerModule.createViewer.mock.calls[0]![1].parts).toEqual([{ triangles: 12, colour: [0.6, 0.6, 0.6] }]);
  });

  it('keeps the colour a part has of its own', async () => {
    draw({ mesh: { ...CUBE, parts: [{ triangles: 6, colour: [0, 0, 1] }, { triangles: 6 }] }, colour: '#ff0000' });

    await waitFor(() => expect(viewerModule.createViewer).toHaveBeenCalledOnce());
    expect(viewerModule.createViewer.mock.calls[0]![1].parts).toEqual([
      { triangles: 6, colour: [0, 0, 1] },
      { triangles: 6, colour: [1, 0, 0] },
    ]);
  });

  it('turns and zooms from the keyboard, and offers to reset once it draws', async () => {
    const user = userEvent.setup();
    const { container } = draw({ mesh: CUBE });

    expect(resetButton()).toBeNull();
    await waitFor(() => expect(resetButton()).not.toBeNull());

    box(container)!.focus();
    await user.keyboard('{ArrowLeft}{ArrowRight}{ArrowUp}{ArrowDown}');
    expect(viewer.turn.mock.calls).toEqual([
      [0.15, 0],
      [-0.15, 0],
      [0, 0.15],
      [0, -0.15],
    ]);

    await user.keyboard('+=-');
    expect(viewer.zoom.mock.calls[0]![0]).toBeCloseTo(1.2);
    expect(viewer.zoom.mock.calls[1]![0]).toBeCloseTo(1.2);
    expect(viewer.zoom.mock.calls[2]![0]).toBeCloseTo(1 / 1.2);

    await user.keyboard('0{Home}');
    expect(viewer.reset).toHaveBeenCalledTimes(2);

    await user.click(resetButton()!);
    expect(viewer.reset).toHaveBeenCalledTimes(3);
    expect(box(container)).not.toBeNull();
  });

  it('leaves other keys to the page', async () => {
    const { container } = draw({ mesh: CUBE });
    await waitFor(() => expect(resetButton()).not.toBeNull());

    const press = (key: string) => {
      const event = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true });
      box(container)!.dispatchEvent(event);
      return event.defaultPrevented;
    };
    expect(press('ArrowLeft')).toBe(true);
    expect(press('a')).toBe(false);
    expect(viewer.turn).toHaveBeenCalledOnce();
  });

  it('draws again when the box changes size', async () => {
    const observers: ResizeObserverCallback[] = [];
    vi.stubGlobal(
      'ResizeObserver',
      class {
        constructor(callback: ResizeObserverCallback) {
          observers.push(callback);
        }
        observe() {}
        unobserve() {}
        disconnect() {}
      },
    );
    draw({ mesh: CUBE });
    await waitFor(() => expect(resetButton()).not.toBeNull());

    observers.forEach((callback) => callback([], {} as ResizeObserver));
    expect(viewer.resize).toHaveBeenCalled();
    vi.unstubAllGlobals();
  });

  it('lets go of the viewer when it leaves and when the model changes', async () => {
    const { rerender, unmount } = draw({ mesh: CUBE });
    await waitFor(() => expect(viewerModule.createViewer).toHaveBeenCalledOnce());

    const second = fakeViewer();
    viewerModule.createViewer.mockReturnValue(second);
    await rerender({ mesh: { ...CUBE, parts: [{ triangles: 12, colour: [0, 1, 0] }] } });

    await waitFor(() => expect(viewerModule.createViewer).toHaveBeenCalledTimes(2));
    expect(viewer.destroy).toHaveBeenCalledOnce();

    unmount();
    expect(second.destroy).toHaveBeenCalledOnce();
  });

  it('stands a skeleton in the place of a model being read', () => {
    const { container } = draw({ loading: true });

    const skeleton = container.querySelector('[data-slot="skeleton"]');
    expect(skeleton).not.toBeNull();
    expect(skeleton?.getAttribute('aria-label')).toBe('Reading the model');
    expect(box(container)).toBeNull();
    expect(viewerModule.createViewer).not.toHaveBeenCalled();
  });

  it('shows the skeleton while loading even with a model', () => {
    const { container } = draw({ loading: true, mesh: CUBE });

    expect(container.querySelector('[data-slot="skeleton"]')).not.toBeNull();
    expect(box(container)).toBeNull();
  });

  it('says why a model cannot be shown', () => {
    const { container } = draw({ error: 'No preview for STEP files.' });

    expect(message(container)).toBe('No preview for STEP files.');
    expect(box(container)).toBeNull();
  });

  it('says so for a model with no faces', () => {
    const { container } = draw({
      mesh: { vertices: [], triangles: [], parts: [] },
    });

    expect(message(container)).toBe('The model has no faces to show.');
  });

  it('says so where the browser has no WebGL, and tells the page', async () => {
    // A browser without WebGL gets no viewer back.
    viewerModule.createViewer.mockReturnValue(undefined);
    const onunavailable = vi.fn();

    const { container } = draw({ mesh: CUBE, onunavailable });

    await waitFor(() => expect(onunavailable).toHaveBeenCalledOnce());
    expect(message(container)).toBe('This browser cannot show the model in 3D.');
    expect(box(container)).toBeNull();
    expect(resetButton()).toBeNull();
  });
});
