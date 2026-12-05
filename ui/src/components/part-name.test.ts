import { render, screen, waitFor } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { PreviewMesh } from '../lib/types';
import { holdFakeApi, type FakeApi } from '../test/fake-api';
import PartName from './part-name.svelte';

// jsdom has no WebGL: the viewer's WebGL module draws nothing.
const viewerModule = vi.hoisted(() => ({
  createViewer: vi.fn(() => ({ turn() {}, zoom() {}, reset() {}, resize() {}, destroy() {} })),
  rgbOf: vi.fn((): [number, number, number] => [0.5, 0.5, 0.5]),
  liftDark: vi.fn((colour: readonly [number, number, number]) => colour),
}));
vi.mock('../../node_modules/@prusa/connect-ui/dist/primitives/model-viewer/viewer.js', () => viewerModule);

const MESH: PreviewMesh = {
  vertices: [0, 0, 0, 10, 0, 0, 0, 10, 0],
  triangles: [0, 1, 2],
  parts: [{ triangles: 1 }],
  bounds: { x: 10, y: 10, z: 0 },
  simplified: false,
  triangles_total: 1,
};

// The meshes are kept for the whole page, so each test reads a file of its own.
let fileNo = 0;
const nextFile = () => `f${++fileNo}`;

const viewer = (name: string) => screen.queryByRole('application', { name });

describe('PartName', () => {
  let api: FakeApi;

  beforeEach(() => {
    ({ api } = holdFakeApi());
    viewerModule.rgbOf.mockClear();
  });

  it('cuts a long name short and passes the caller its class', () => {
    render(PartName, { props: { name: 'a-very-long-part-name.stl', requestId: 'r1', fileId: nextFile(), class: 'line-through' } });

    const name = screen.getByText('a-very-long-part-name.stl');
    expect(name).toHaveClass('min-w-0', 'truncate', 'line-through');
    expect(name).toHaveAttribute('tabindex', '0');
  });

  it('shows the part’s model when hovered, read only then', async () => {
    const user = userEvent.setup();
    const fileId = nextFile();
    api.fileMesh.mockResolvedValue(MESH);
    render(PartName, { props: { name: 'bracket.stl', requestId: 'r1', fileId, colour: '#fa6831ff' } });

    expect(api.fileMesh).not.toHaveBeenCalled();
    await user.hover(screen.getByText('bracket.stl'));

    await waitFor(() => expect(viewer('bracket.stl')).not.toBeNull());
    expect(api.fileMesh).toHaveBeenCalledWith('r1', fileId);
    await waitFor(() => expect(viewerModule.rgbOf).toHaveBeenCalledWith('#fa6831'));
  });

  it('closes the model once the pointer leaves', async () => {
    const user = userEvent.setup();
    api.fileMesh.mockResolvedValue(MESH);
    render(PartName, { props: { name: 'bracket.stl', requestId: 'r1', fileId: nextFile() } });

    await user.hover(screen.getByText('bracket.stl'));
    await waitFor(() => expect(viewer('bracket.stl')).not.toBeNull());
    await user.unhover(screen.getByText('bracket.stl', { selector: '[tabindex]' }));

    await waitFor(() => expect(viewer('bracket.stl')).toBeNull());
  });

  it('opens the preview beside the name, or where asked', async () => {
    const user = userEvent.setup();
    api.fileMesh.mockReturnValue(new Promise(() => undefined));
    const first = render(PartName, { props: { name: 'bracket.stl', requestId: 'r1', fileId: nextFile() } });

    expect(screen.getByText('bracket.stl')).toHaveClass('leading-normal');
    await user.hover(screen.getByText('bracket.stl'));
    await waitFor(() => expect(document.querySelector('[data-slot="tooltip-content"]')).not.toBeNull());
    expect(document.querySelector('[data-slot="tooltip-content"]')).toHaveAttribute('data-side', 'right');
    expect(document.querySelector('[data-slot="tooltip-content"]')).toHaveAttribute('data-align', 'start');
    first.unmount();

    render(PartName, { props: { name: 'hinge.stl', requestId: 'r1', fileId: nextFile(), side: 'top' } });
    await user.hover(screen.getByText('hinge.stl'));
    await waitFor(() => expect(document.querySelector('[data-slot="tooltip-content"]')).toHaveAttribute('data-side', 'top'));
  });

  it('shows the model on keyboard focus too', async () => {
    const user = userEvent.setup();
    api.fileMesh.mockResolvedValue(MESH);
    render(PartName, { props: { name: 'bracket.stl', requestId: 'r1', fileId: nextFile() } });

    await user.tab();
    // Opened at once by the focus, the tooltip is not yet placed, which
    // Testing Library's role query reads as hidden; the box is there.
    await waitFor(() => expect(document.querySelector('[role="application"][aria-label="bracket.stl"]')).not.toBeNull());
    expect(api.fileMesh).toHaveBeenCalledOnce();
  });

  it('stands a skeleton while the model is read', async () => {
    const user = userEvent.setup();
    api.fileMesh.mockReturnValue(new Promise(() => undefined));
    render(PartName, { props: { name: 'bracket.stl', requestId: 'r1', fileId: nextFile() } });

    await user.hover(screen.getByText('bracket.stl'));
    expect(await screen.findByLabelText('Reading the model')).toBeInTheDocument();
  });

  it('reads a file once for the page, however often it is hovered', async () => {
    const user = userEvent.setup();
    const fileId = nextFile();
    api.fileMesh.mockResolvedValue(MESH);
    render(PartName, { props: { name: 'first.stl', requestId: 'r1', fileId } });
    render(PartName, { props: { name: 'second.stl', requestId: 'r1', fileId } });

    await user.hover(screen.getByText('first.stl', { selector: '[tabindex]' }));
    await waitFor(() => expect(viewer('first.stl')).not.toBeNull());
    await user.unhover(screen.getByText('first.stl', { selector: '[tabindex]' }));
    await waitFor(() => expect(viewer('first.stl')).toBeNull());

    await user.hover(screen.getByText('second.stl', { selector: '[tabindex]' }));
    await waitFor(() => expect(viewer('second.stl')).not.toBeNull());

    expect(api.fileMesh).toHaveBeenCalledOnce();
  });

  it('says so when there is no preview, and tries again on the next part', async () => {
    const user = userEvent.setup();
    const fileId = nextFile();
    api.fileMesh.mockRejectedValueOnce(new Error('STEP files have no preview')).mockResolvedValue(MESH);
    render(PartName, { props: { name: 'first.step', requestId: 'r1', fileId } });
    render(PartName, { props: { name: 'second.step', requestId: 'r1', fileId } });

    await user.hover(screen.getByText('first.step', { selector: '[tabindex]' }));
    expect(await screen.findByText('No preview of this part.')).toBeInTheDocument();
    await user.unhover(screen.getByText('first.step', { selector: '[tabindex]' }));

    // A failed read is not kept, so another name of the file reads it again.
    await user.hover(screen.getByText('second.step', { selector: '[tabindex]' }));
    await waitFor(() => expect(viewer('second.step')).not.toBeNull());
    expect(api.fileMesh).toHaveBeenCalledTimes(2);
  });

  it('tells the caller when the pointer or focus is on it', async () => {
    const user = userEvent.setup();
    const onhover = vi.fn();
    api.fileMesh.mockResolvedValue(MESH);
    render(PartName, { props: { name: 'bracket.stl', requestId: 'r1', fileId: nextFile(), onhover } });

    await user.hover(screen.getByText('bracket.stl'));
    expect(onhover).toHaveBeenLastCalledWith(true);
    await user.unhover(screen.getByText('bracket.stl', { selector: '[tabindex]' }));
    expect(onhover).toHaveBeenLastCalledWith(false);
    await user.tab();
    expect(onhover).toHaveBeenLastCalledWith(true);
    await user.tab();
    expect(onhover).toHaveBeenLastCalledWith(false);
  });

  describe('without a file', () => {
    it('is a plain name with its full text as a title', () => {
      render(PartName, { props: { name: 'a-very-long-part-name.stl', requestId: 'r1' } });

      const name = screen.getByText('a-very-long-part-name.stl');
      expect(name).toHaveClass('min-w-0', 'truncate');
      expect(name).toHaveAttribute('title', 'a-very-long-part-name.stl');
      expect(name).not.toHaveAttribute('tabindex');
    });

    it('shows no model, but still reports the pointer', async () => {
      const user = userEvent.setup();
      const onhover = vi.fn();
      render(PartName, { props: { name: 'bracket.stl', requestId: 'r1', onhover } });

      await user.hover(screen.getByText('bracket.stl'));
      expect(onhover).toHaveBeenLastCalledWith(true);
      await user.unhover(screen.getByText('bracket.stl'));
      expect(onhover).toHaveBeenLastCalledWith(false);
      expect(api.fileMesh).not.toHaveBeenCalled();
      expect(screen.queryByLabelText('Reading the model')).toBeNull();
    });
  });
});
