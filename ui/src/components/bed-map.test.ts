import { render, screen } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';

import BedMap, { type MapObject } from './bed-map.svelte';

const SQUARE = (x: number, y: number, size = 10): [number, number][] => [
  [x, y],
  [x + size, y],
  [x + size, y + size],
  [x, y + size],
];
const BED: [number, number][] = [
  [0, 0],
  [250, 0],
  [250, 210],
  [0, 210],
];

const OBJECTS: MapObject[] = [
  { id: 0, name: 'bracket_id_0', label: 'PR-1 bracket.stl', polygon: SQUARE(10, 10), colour: '#fa6831' },
  { id: 1, name: 'hinge_id_1', polygon: SQUARE(100, 50, 20) },
];

const svg = () => screen.getByRole('group', { name: 'Objects on the bed, seen from above' });
const object = (container: HTMLElement, id: number) =>
  [...container.querySelectorAll<SVGGElement>('svg > g')].find((g) => g.getAttribute('aria-label')?.startsWith(`Object ${id}:`))!;
const shape = (container: HTMLElement, id: number) => object(container, id).querySelector('polygon')!;

describe('BedMap', () => {
  it('draws each object with an outline, named and numbered', () => {
    const { container } = render(BedMap, { props: { objects: OBJECTS, bed: BED } });

    expect(svg()).toBeInTheDocument();
    expect(object(container, 0)).toHaveAttribute('aria-label', 'Object 0: PR-1 bracket.stl');
    expect(object(container, 1)).toHaveAttribute('aria-label', 'Object 1: hinge_id_1');
    expect(object(container, 0).querySelector('title')?.textContent).toBe('0 · PR-1 bracket.stl');
    expect(object(container, 1).querySelector('text')?.textContent).toBe('1');
    expect(screen.getByText('Numbers are the object numbers on the printer.')).toBeInTheDocument();
  });

  it('frames the bed and flips y so the back of the bed is at the top', () => {
    const { container } = render(BedMap, { props: { objects: OBJECTS, bed: BED } });

    expect(svg()).toHaveAttribute('viewBox', '0 0 250 210');
    // The bed's own outline, then each object, with y measured from the top.
    expect(container.querySelector('svg > polygon')).toHaveAttribute('points', '0,210 250,210 250,0 0,0');
    expect(shape(container, 0)).toHaveAttribute('points', '10,200 20,200 20,190 10,190');
    // The number sits in the middle of the object, flipped as well.
    expect(object(container, 0).querySelector('circle')).toHaveAttribute('cy', '195');
    // A grid line every 50 mm.
    expect(container.querySelectorAll('svg > line')).toHaveLength(6 + 5);
  });

  it('frames the objects with a margin when the bed has no outline', () => {
    const { container } = render(BedMap, { props: { objects: [OBJECTS[0]!] } });

    expect(svg()).toHaveAttribute('viewBox', '0 0 30 30');
    expect(container.querySelector('svg > polygon')).toBeNull();
    expect(shape(container, 0)).toHaveAttribute('points', '10,20 20,20 20,10 10,10');
  });

  it('paints an object in its material’s colour, else the primary colour', () => {
    const { container } = render(BedMap, { props: { objects: OBJECTS, bed: BED } });

    expect(shape(container, 0)).toHaveAttribute('fill', '#fa6831');
    expect(shape(container, 0)).toHaveAttribute('fill-opacity', '0.55');
    expect(shape(container, 1)).toHaveAttribute('fill', 'currentColor');
    expect(shape(container, 1)).toHaveClass('text-primary');
  });

  it('hatches and crosses an object the printer skipped', () => {
    const { container } = render(BedMap, {
      props: { objects: [OBJECTS[0]!, { ...OBJECTS[1]!, cancelled: true }], bed: BED, onpick: () => undefined },
    });

    const skipped = object(container, 1);
    expect(skipped).toHaveAttribute('aria-label', 'Object 1: hinge_id_1, skipped on the printer');
    expect(skipped.querySelector('title')?.textContent).toBe('1 · hinge_id_1 (skipped on the printer)');
    const fill = shape(container, 1).getAttribute('fill')!;
    expect(fill).toMatch(/^url\(#bed-map-hatch-.+\)$/);
    expect(container.querySelector(`pattern[id="${fill.slice(5, -1)}"]`)).not.toBeNull();
    expect(skipped.querySelectorAll('line.stroke-destructive')).toHaveLength(2);
    expect(skipped.querySelector('text')).toBeNull();
    expect(screen.getByText('✕ skipped on the printer')).toBeInTheDocument();
  });

  it('dashes and fades an object taken off the bed', () => {
    const { container } = render(BedMap, { props: { objects: [{ ...OBJECTS[0]!, off: true }], bed: BED } });

    expect(object(container, 0)).toHaveAttribute('aria-label', 'Object 0: PR-1 bracket.stl, taken off the bed');
    expect(shape(container, 0)).toHaveAttribute('fill-opacity', '0.2');
    expect(shape(container, 0)).toHaveAttribute('stroke-dasharray');
    expect(screen.queryByText('✕ skipped on the printer')).toBeNull();
  });

  it('does not dash an object that was skipped as well', () => {
    const { container } = render(BedMap, { props: { objects: [{ ...OBJECTS[0]!, off: true, cancelled: true }], bed: BED } });

    expect(shape(container, 0)).not.toHaveAttribute('stroke-dasharray');
  });

  it('draws a ticked object in red', () => {
    const { container } = render(BedMap, { props: { objects: [{ ...OBJECTS[0]!, marked: true }], bed: BED } });

    expect(object(container, 0)).toHaveAttribute('aria-label', 'Object 0: PR-1 bracket.stl, ticked');
    expect(shape(container, 0)).toHaveAttribute('fill', 'currentColor');
    expect(shape(container, 0)).toHaveClass('text-destructive');
  });

  it('keeps the hatch for a ticked object the printer skipped', () => {
    const { container } = render(BedMap, { props: { objects: [{ ...OBJECTS[0]!, marked: true, cancelled: true }], bed: BED } });

    expect(shape(container, 0).getAttribute('fill')).toMatch(/^url\(#bed-map-hatch-/);
    expect(shape(container, 0)).not.toHaveClass('text-destructive');
  });

  it('lights up the highlighted object', () => {
    const { container } = render(BedMap, { props: { objects: OBJECTS, bed: BED, highlight: 1 } });

    expect(shape(container, 1)).toHaveClass('stroke-primary');
    expect(shape(container, 1)).toHaveAttribute('fill-opacity', '0.85');
    expect(object(container, 1).querySelector('circle')).toHaveClass('fill-primary');
    expect(shape(container, 0)).not.toHaveClass('stroke-primary');
  });

  it('reports the object under the pointer or the focus', async () => {
    const user = userEvent.setup();
    const onhover = vi.fn();
    const { container } = render(BedMap, { props: { objects: OBJECTS, bed: BED, onhover, onpick: () => undefined } });

    await user.hover(object(container, 1));
    expect(onhover).toHaveBeenLastCalledWith(1);
    await user.unhover(object(container, 1));
    expect(onhover).toHaveBeenLastCalledWith(undefined);

    await user.tab();
    expect(onhover).toHaveBeenLastCalledWith(0);
    await user.tab();
    expect(onhover).toHaveBeenCalledWith(undefined);
    expect(onhover).toHaveBeenLastCalledWith(1);
  });

  it('picks an object by click, Enter or Space', async () => {
    const user = userEvent.setup();
    const onpick = vi.fn();
    render(BedMap, { props: { objects: OBJECTS, bed: BED, onpick } });

    await user.click(screen.getByRole('button', { name: 'Object 1: hinge_id_1' }));
    expect(onpick).toHaveBeenLastCalledWith(1);

    screen.getByRole('button', { name: 'Object 0: PR-1 bracket.stl' }).focus();
    await user.keyboard('{Enter}');
    expect(onpick).toHaveBeenLastCalledWith(0);
    await user.keyboard(' ');
    expect(onpick).toHaveBeenCalledTimes(3);
    await user.keyboard('a');
    expect(onpick).toHaveBeenCalledTimes(3);
  });

  it('does not let a skipped object be picked', async () => {
    const user = userEvent.setup();
    const onpick = vi.fn();
    const { container } = render(BedMap, { props: { objects: [{ ...OBJECTS[0]!, cancelled: true }], bed: BED, onpick } });

    const skipped = object(container, 0);
    expect(skipped).toHaveAttribute('role', 'img');
    expect(skipped).not.toHaveAttribute('tabindex');
    await user.click(skipped);
    skipped.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    expect(onpick).not.toHaveBeenCalled();
  });

  it('draws pictures, not buttons, when nothing can be picked', () => {
    render(BedMap, { props: { objects: OBJECTS, bed: BED } });

    expect(screen.queryAllByRole('button')).toHaveLength(0);
    expect(screen.getAllByRole('img')).toHaveLength(2);
  });

  it('counts the objects the G-code gave no outline', () => {
    const { container, unmount } = render(BedMap, {
      props: { objects: [...OBJECTS, { id: 2, name: 'lid' }, { id: 3, name: 'peg', polygon: [[0, 0], [1, 1]] }], bed: BED },
    });

    expect(container.querySelectorAll('svg > g')).toHaveLength(2);
    expect(screen.getByText('2 objects without an outline in the G-code')).toBeInTheDocument();
    unmount();

    render(BedMap, { props: { objects: [...OBJECTS, { id: 2, name: 'lid' }], bed: BED } });
    expect(screen.getByText('1 object without an outline in the G-code')).toBeInTheDocument();
  });

  it('draws nothing when no object has an outline', () => {
    const { container } = render(BedMap, {
      props: { objects: [{ id: 0, name: 'a' }, { id: 1, name: 'b', polygon: [[0, 0], [5, 5]] }], bed: BED },
    });

    expect(container.querySelector('figure')).toBeNull();
  });
});
