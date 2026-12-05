import { render, screen, waitFor } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { PreviewMesh } from '../lib/types';
import { deferred, json, mockFetch } from '../test/fetch';
import ModelPreview from './ModelPreview.svelte';

// The WebGL half of the viewer. By default it is the real one, which finds no
// WebGL in jsdom; a test that wants a drawn model hands it a fake viewer.
const webgl = vi.hoisted(() => ({ createViewer: vi.fn(), rgbOf: vi.fn() }));
vi.mock('../../node_modules/@prusa/connect-ui/dist/primitives/model-viewer/viewer.js', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../node_modules/@prusa/connect-ui/dist/primitives/model-viewer/viewer.js')>();
  webgl.createViewer.mockImplementation(actual.createViewer);
  webgl.rgbOf.mockImplementation(actual.rgbOf);
  return { ...actual, createViewer: webgl.createViewer, rgbOf: webgl.rgbOf };
});

const mesh: PreviewMesh = {
  vertices: [0, 0, 0, 10, 0, 0, 0, 20, 0],
  triangles: [0, 1, 2],
  parts: [{ name: 'body', triangles: 1 }],
  bounds: { x: 10.4, y: 19.6, z: 30 },
  simplified: false,
  triangles_total: 1,
};

const URL = '/api/drafts/d1/mesh';

const fakeViewer = () => ({ turn: vi.fn(), zoom: vi.fn(), reset: vi.fn(), resize: vi.fn(), destroy: vi.fn() });

describe('ModelPreview', () => {
  beforeEach(async () => {
    const actual = await vi.importActual<typeof import('../../node_modules/@prusa/connect-ui/dist/primitives/model-viewer/viewer.js')>('../../node_modules/@prusa/connect-ui/dist/primitives/model-viewer/viewer.js');
    webgl.createViewer.mockReset().mockImplementation(actual.createViewer);
    webgl.rgbOf.mockReset().mockImplementation(() => [1, 0.5, 0]);
  });

  it('shows that it is reading the model until the mesh arrives', async () => {
    const answer = deferred<unknown>();
    const { calls } = mockFetch({ [URL]: () => answer.promise });
    render(ModelPreview, { url: URL, label: 'bracket.stl' });
    expect(screen.getByLabelText('Reading the model')).toBeInTheDocument();
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0]!.path).toBe(URL);
    answer.resolve(mesh);
    await waitFor(() => expect(screen.queryByLabelText('Reading the model')).not.toBeInTheDocument());
  });

  it('says the model’s size in whole millimetres', async () => {
    mockFetch({ [URL]: mesh });
    render(ModelPreview, { url: URL, label: 'bracket.stl' });
    expect(await screen.findByText('10 × 20 × 30 mm')).toBeInTheDocument();
  });

  it('falls back to a message where the browser has no WebGL', async () => {
    mockFetch({ [URL]: mesh });
    render(ModelPreview, { url: URL, label: 'bracket.stl' });
    expect(await screen.findByText('This browser cannot show the model in 3D.')).toBeInTheDocument();
    expect(webgl.createViewer).toHaveBeenCalled();
    expect(webgl.createViewer.mock.results[0]!.value).toBeUndefined();
    expect(screen.queryByRole('application')).not.toBeInTheDocument();
    // The size and the large view still work without the drawing.
    expect(screen.getByText('10 × 20 × 30 mm')).toBeInTheDocument();
  });

  it('draws the model with WebGL, tinted by the material’s colour without its alpha', async () => {
    const viewer = fakeViewer();
    webgl.createViewer.mockReturnValue(viewer);
    mockFetch({ [URL]: mesh });
    render(ModelPreview, { url: URL, label: 'bracket.stl', colour: '#ff8800cc' });
    const view = await screen.findByRole('application', { name: 'bracket.stl' });
    expect(view.querySelector('canvas')).toBeInTheDocument();
    await waitFor(() => expect(webgl.createViewer).toHaveBeenCalled());
    expect(webgl.rgbOf).toHaveBeenCalledWith('#ff8800');
    const [canvas, drawn] = webgl.createViewer.mock.calls[0]!;
    expect(canvas).toBeInstanceOf(HTMLCanvasElement);
    expect(drawn).toMatchObject({ vertices: mesh.vertices, triangles: mesh.triangles, parts: [{ triangles: 1 }] });

    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Reset the view' }));
    expect(viewer.reset).toHaveBeenCalled();
    view.focus();
    await user.keyboard('{ArrowLeft}+');
    expect(viewer.turn).toHaveBeenCalled();
    expect(viewer.zoom).toHaveBeenCalled();
  });

  it('shows why the model could not be read', async () => {
    mockFetch({ [URL]: json(422, { error: 'The model has no triangles we can read.' }) });
    render(ModelPreview, { url: URL, label: 'broken.stl' });
    expect(await screen.findByText('The model has no triangles we can read.')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Enlarge/ })).not.toBeInTheDocument();
  });

  it('says a model with no faces has nothing to show', async () => {
    mockFetch({ [URL]: { ...mesh, vertices: [], triangles: [], parts: [] } });
    render(ModelPreview, { url: URL, label: 'empty.stl' });
    expect(await screen.findByText('The model has no faces to show.')).toBeInTheDocument();
  });

  it('opens a large view in a dialog', async () => {
    webgl.createViewer.mockImplementation(() => fakeViewer());
    mockFetch({ [URL]: mesh });
    render(ModelPreview, { url: URL, label: 'bracket.stl' });
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Enlarge bracket.stl' }));
    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveAccessibleName('bracket.stl');
    expect(dialog).toHaveTextContent('10 × 20 × 30 mm. Drag to turn, scroll or pinch to zoom.');
    await waitFor(() => expect(screen.getAllByRole('application', { name: 'bracket.stl' })).toHaveLength(2));
  });

  it('reads the mesh only once', async () => {
    const { calls } = mockFetch({ [URL]: mesh });
    render(ModelPreview, { url: URL, label: 'bracket.stl' });
    await screen.findByText('10 × 20 × 30 mm');
    expect(calls).toHaveLength(1);
  });
});
