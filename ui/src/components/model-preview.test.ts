import { render, screen, waitFor } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { PreviewMesh } from '../lib/types';
import { showAll, watchedCount } from '../test/observers';
import ModelPreview from './model-preview.svelte';

// jsdom has no WebGL: the viewer's WebGL module is a fake that draws nothing.
const viewerModule = vi.hoisted(() => ({
  createViewer: vi.fn(() => ({ turn() {}, zoom() {}, reset() {}, resize() {}, destroy() {} })),
  rgbOf: vi.fn((): [number, number, number] => [0.5, 0.5, 0.5]),
  liftDark: vi.fn((colour: readonly [number, number, number]) => colour),
}));
vi.mock('../../node_modules/@prusa/connect-ui/dist/primitives/model-viewer/viewer.js', () => viewerModule);

const MESH: PreviewMesh = {
  vertices: [0, 0, 0, 120.4, 0, 0, 0, 79.6, 40],
  triangles: [0, 1, 2],
  parts: [{ triangles: 1 }],
  bounds: { x: 120.4, y: 79.6, z: 40 },
  simplified: false,
  triangles_total: 1,
};

const skeleton = () => document.querySelector('[data-slot="skeleton"]');

describe('ModelPreview', () => {
  beforeEach(() => {
    viewerModule.createViewer.mockClear();
    viewerModule.rgbOf.mockClear();
  });

  it('reads the model only once it comes on screen', async () => {
    const load = vi.fn(() => Promise.resolve(MESH));
    render(ModelPreview, { props: { load, label: 'bracket.stl' } });

    expect(skeleton()).toHaveAttribute('aria-label', 'Reading the model');
    expect(load).not.toHaveBeenCalled();
    expect(watchedCount()).toBe(1);

    showAll();
    expect(load).toHaveBeenCalledOnce();
    // It stops watching once started, so scrolling back reads nothing more.
    expect(watchedCount()).toBe(0);
    showAll();
    expect(load).toHaveBeenCalledOnce();

    await screen.findByText('120 × 80 × 40 mm');
    expect(skeleton()).toBeNull();
    expect(screen.getByRole('application', { name: 'bracket.stl' })).toBeInTheDocument();
  });

  it('says why the model cannot be shown', async () => {
    const load = vi.fn(() => Promise.reject({ problem: { detail: 'No preview for STEP files.' } }));
    render(ModelPreview, { props: { load, label: 'part.step' } });

    showAll();

    expect(await screen.findByText('No preview for STEP files.')).toBeInTheDocument();
    expect(skeleton()).toBeNull();
    expect(screen.queryByRole('button', { name: 'Enlarge part.step' })).toBeNull();
  });

  it('tints the model in the material’s colour, without its alpha', async () => {
    render(ModelPreview, { props: { load: () => Promise.resolve(MESH), label: 'bracket.stl', colour: '#fa6831ff' } });

    showAll();
    await waitFor(() => expect(viewerModule.createViewer).toHaveBeenCalled());
    expect(viewerModule.rgbOf).toHaveBeenCalledWith('#fa6831');
  });

  it('opens a large viewer with the size and how to turn it', async () => {
    const user = userEvent.setup();
    render(ModelPreview, { props: { load: () => Promise.resolve(MESH), label: 'bracket.stl' } });

    showAll();
    await user.click(await screen.findByRole('button', { name: 'Enlarge bracket.stl' }));

    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveAccessibleName('bracket.stl');
    expect(dialog).toHaveTextContent('120 × 80 × 40 mm. Drag to turn, scroll to zoom.');
    expect(screen.getAllByRole('application', { name: 'bracket.stl' })).toHaveLength(2);
  });

  it('says how much of a simplified model it shows', async () => {
    const user = userEvent.setup();
    const simplified = { ...MESH, triangles: Array.from({ length: 3000 }, (_, i) => i % 3), simplified: true, triangles_total: 25000 };
    render(ModelPreview, { props: { load: () => Promise.resolve(simplified), label: 'statue.stl' } });

    showAll();
    await user.click(await screen.findByRole('button', { name: 'Enlarge statue.stl' }));

    expect(await screen.findByRole('dialog')).toHaveTextContent(
      `shown with ${(1000).toLocaleString()} of ${(25000).toLocaleString()} triangles`,
    );
  });
});
