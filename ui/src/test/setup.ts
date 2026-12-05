// What jsdom lacks and the library's components reach for, filled in once
// for every test file, and Testing Library's matchers.
import '@testing-library/jest-dom/vitest';

import { afterEach, beforeEach, vi } from 'vitest';

import { resetObservers } from './observers';

class NoResizeObserver {
  observe(): void {}
  unobserve(): void {}
  disconnect(): void {}
}

globalThis.ResizeObserver ??= NoResizeObserver as unknown as typeof ResizeObserver;

window.matchMedia ??= ((query: string) => ({
  matches: false,
  media: query,
  onchange: null,
  addListener: () => undefined,
  removeListener: () => undefined,
  addEventListener: () => undefined,
  removeEventListener: () => undefined,
  dispatchEvent: () => false,
})) as typeof window.matchMedia;

Element.prototype.scrollIntoView ??= function scrollIntoView() {};
Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.setPointerCapture ??= () => undefined;
Element.prototype.releasePointerCapture ??= () => undefined;

// Svelte's transitions run on the Web Animations API, which jsdom does not
// have: an animation that finishes at once.
Element.prototype.animate ??= function animate() {
  const animation = {
    onfinish: null as null | (() => void),
    oncancel: null as null | (() => void),
    currentTime: 0,
    playState: 'finished',
    finished: Promise.resolve(),
    cancel() {
      animation.oncancel?.();
    },
    finish() {
      animation.onfinish?.();
    },
    play() {},
    pause() {},
    reverse() {},
    addEventListener() {},
    removeEventListener() {},
  };
  queueMicrotask(() => animation.onfinish?.());
  return animation as unknown as Animation;
};
Element.prototype.getAnimations ??= () => [];

// jsdom has no canvas and logs that it has none on every call: a browser
// without WebGL or a 2D context answers null, quietly.
HTMLCanvasElement.prototype.getContext = (() => null) as typeof HTMLCanvasElement.prototype.getContext;

// A dialog locks the page's body while open and lets go of it on a timer; a
// test starts from a body no earlier dialog still holds.
beforeEach(() => {
  document.body.removeAttribute('style');
});

afterEach(() => {
  resetObservers();
  vi.useRealTimers();
});
