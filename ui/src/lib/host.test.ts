import { beforeEach, describe, expect, it, vi } from 'vitest';

import { fakeHost } from '../test/fake-api';

// The holder is module state, so each test reads a fresh copy of the module.
const load = async () => {
  vi.resetModules();
  return import('./host');
};

describe('the held host', () => {
  beforeEach(() => {
    vi.resetModules();
  });

  it('refuses a page drawn before the setup ran', async () => {
    const { heldApi, heldHost } = await load();

    expect(() => heldApi()).toThrow('print-requests drew a page before its setup ran');
    expect(() => heldHost()).toThrow('print-requests drew a page before its setup ran');
  });

  it('holds the host and an Api on it', async () => {
    const { heldApi, heldHost, holdHost } = await load();
    const { Api } = await import('./api');
    const { host, call } = fakeHost();
    call.mockResolvedValue({});

    holdHost(host);

    expect(heldHost()).toBe(host);
    expect(heldApi()).toBeInstanceOf(Api);
    expect(heldApi()).toBe(heldApi());
    await heldApi().status();
    expect(call).toHaveBeenCalledOnce();
  });

  it('forgets the host once it is aborted', async () => {
    const { heldApi, holdHost } = await load();
    const { host, controller } = fakeHost();

    holdHost(host);
    controller.abort();

    expect(() => heldApi()).toThrow();
  });

  it('ignores a host already aborted', async () => {
    const { heldHost, holdHost } = await load();
    const { host, controller } = fakeHost();
    controller.abort();

    holdHost(host);

    expect(() => heldHost()).toThrow();
  });

  it('keeps the next host when the one before it is aborted', async () => {
    const { heldHost, holdHost } = await load();
    const first = fakeHost();
    const second = fakeHost();

    holdHost(first.host);
    holdHost(second.host);
    first.controller.abort();

    expect(heldHost()).toBe(second.host);
  });
});
