// An IntersectionObserver a test drives: nothing is on screen until the
// test says so with showAll().
type Watched = { callback: IntersectionObserverCallback; observer: IntersectionObserver; nodes: Set<Element> };

const watching = new Set<Watched>();

class FakeIntersectionObserver {
  readonly root = null;
  readonly rootMargin = '0px';
  readonly thresholds = [0];
  readonly #entry: Watched;

  constructor(callback: IntersectionObserverCallback) {
    this.#entry = { callback, observer: this as unknown as IntersectionObserver, nodes: new Set() };
    watching.add(this.#entry);
  }

  observe(node: Element): void {
    this.#entry.nodes.add(node);
  }

  unobserve(node: Element): void {
    this.#entry.nodes.delete(node);
  }

  disconnect(): void {
    this.#entry.nodes.clear();
    watching.delete(this.#entry);
  }

  takeRecords(): IntersectionObserverEntry[] {
    return [];
  }
}

globalThis.IntersectionObserver = FakeIntersectionObserver as unknown as typeof IntersectionObserver;

/** Brings every watched element on screen, as scrolling to it would. */
export const showAll = (): void => {
  for (const entry of [...watching]) {
    const records = [...entry.nodes].map(
      (target) => ({ target, isIntersecting: true, intersectionRatio: 1 }) as unknown as IntersectionObserverEntry,
    );
    if (records.length) entry.callback(records, entry.observer);
  }
};

/** How many elements wait to come on screen. */
export const watchedCount = (): number => [...watching].reduce((n, e) => n + e.nodes.size, 0);

export const resetObservers = (): void => {
  watching.clear();
};
