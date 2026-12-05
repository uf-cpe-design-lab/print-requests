// What jsdom lacks and the library's components reach for, and the
// jest-dom matchers (toBeInTheDocument, toHaveValue, ...).
import '@testing-library/jest-dom/vitest';

import { afterEach, vi } from 'vitest';

class NoopObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
  takeRecords() {
    return [];
  }
}

if (!('ResizeObserver' in window)) {
  Object.defineProperty(window, 'ResizeObserver', { writable: true, configurable: true, value: NoopObserver });
}

// A box counts as on screen as soon as it is observed, so ModelPreview reads
// its mesh in a test as it does when it scrolls into view.
class VisibleObserver {
  constructor(private readonly callback: IntersectionObserverCallback) {}
  observe(target: Element) {
    const entry = { isIntersecting: true, target, intersectionRatio: 1 } as unknown as IntersectionObserverEntry;
    queueMicrotask(() => this.callback([entry], this as unknown as IntersectionObserver));
  }
  unobserve() {}
  disconnect() {}
  takeRecords() {
    return [];
  }
}
Object.defineProperty(window, 'IntersectionObserver', { writable: true, configurable: true, value: VisibleObserver });

if (!window.matchMedia) {
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    configurable: true,
    value: (query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addListener() {},
      removeListener() {},
      addEventListener() {},
      removeEventListener() {},
      dispatchEvent: () => false,
    }),
  });
}

Element.prototype.scrollIntoView ??= function scrollIntoView() {};
Element.prototype.hasPointerCapture ??= () => false;
Element.prototype.releasePointerCapture ??= () => {};
Element.prototype.setPointerCapture ??= () => {};
window.scrollTo = (() => {}) as typeof window.scrollTo;

afterEach(() => {
  vi.useRealTimers();
  // A dialog unmounted while open leaves bits-ui's scroll lock and
  // pointer-events: none on the body.
  document.body.removeAttribute('style');
  document.title = '';
});

// jsdom draws nothing: a canvas has no context, as in a browser without
// WebGL. Tests that want a viewer mock the WebGL module instead.
HTMLCanvasElement.prototype.getContext = (() => null) as typeof HTMLCanvasElement.prototype.getContext;
