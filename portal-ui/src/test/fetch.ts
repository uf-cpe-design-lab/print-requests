// A fetch that answers by route, and remembers what it was asked.
import { vi } from 'vitest';

export interface Call {
  method: string;
  path: string;
  headers: Record<string, string>;
  body: unknown;
}

/** A route's answer: a value sent as 200 JSON, a Response, or a function of the call. */
export type Reply = unknown | Response | ((call: Call) => unknown | Response | Promise<unknown | Response>);

export const json = (status: number, body?: unknown): Response =>
  new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });

/** A promise kept open until the test resolves it. */
export function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((yes, no) => {
    resolve = yes;
    reject = no;
  });
  return { promise, resolve, reject };
}

/**
 * Replaces fetch. Routes are keyed "METHOD /path" (GET when the method is
 * left out); a list of replies answers one per call and repeats the last.
 */
export function mockFetch(routes: Record<string, Reply | Reply[]>) {
  const calls: Call[] = [];
  const counts = new Map<string, number>();
  const fetch = vi.fn(async (input: RequestInfo | URL, init: RequestInit = {}) => {
    const url = new URL(String(input), 'http://portal.test');
    const method = (init.method ?? 'GET').toUpperCase();
    const path = url.pathname + url.search;
    const headers = Object.fromEntries(Object.entries((init.headers ?? {}) as Record<string, string>));
    const body = typeof init.body === 'string' ? JSON.parse(init.body) : init.body;
    const call: Call = { method, path, headers, body };
    calls.push(call);

    const key = [`${method} ${path}`, `${method} ${url.pathname}`, method === 'GET' ? path : '', method === 'GET' ? url.pathname : ''].find(
      (k) => k && k in routes,
    );
    if (key === undefined) return json(404, { error: `no route for ${method} ${path}` });
    const replies = routes[key];
    let reply: Reply;
    if (Array.isArray(replies)) {
      const n = counts.get(key) ?? 0;
      counts.set(key, n + 1);
      reply = replies[Math.min(n, replies.length - 1)];
    } else {
      reply = replies;
    }
    const answer = typeof reply === 'function' ? await (reply as (c: Call) => unknown)(call) : reply;
    return answer instanceof Response ? answer : json(200, answer);
  });
  vi.stubGlobal('fetch', fetch);
  return { fetch, calls, of: (method: string, path: string) => calls.filter((c) => c.method === method && c.path.startsWith(path)) };
}
