import { beforeEach, describe, expect, it, vi } from 'vitest';

import { json, mockFetch } from '../test/fetch';
import { FakeXHR, mockXHR } from '../test/xhr';
import { ApiError, get, send, upload } from './api';

const caught = async (promise: Promise<unknown>): Promise<ApiError> => {
  try {
    await promise;
  } catch (err) {
    return err as ApiError;
  }
  throw new Error('it did not fail');
};

describe('get', () => {
  it('asks for JSON with the session cookie and answers the body', async () => {
    const { fetch } = mockFetch({ '/api/config': { service_name: 'Example Makerspace' } });
    await expect(get('/api/config')).resolves.toEqual({ service_name: 'Example Makerspace' });
    expect(fetch).toHaveBeenCalledWith('/api/config', { headers: { Accept: 'application/json' }, credentials: 'same-origin' });
  });

  it('answers undefined for an empty body', async () => {
    mockFetch({ '/api/empty': new Response('', { status: 200 }) });
    await expect(get('/api/empty')).resolves.toBeUndefined();
  });

  it('turns the server’s error into an ApiError with its status', async () => {
    mockFetch({ '/api/track/nope': json(404, { error: 'This tracking link does not exist.' }) });
    const err = await caught(get('/api/track/nope'));
    expect(err).toBeInstanceOf(ApiError);
    expect(err.message).toBe('This tracking link does not exist.');
    expect(err.status).toBe(404);
  });

  it('says the status when the error page is not JSON', async () => {
    mockFetch({ '/api/config': new Response('<html>Bad gateway</html>', { status: 502 }) });
    const err = await caught(get('/api/config'));
    expect(err.message).toBe('The server answered 502. Try again in a minute.');
    expect(err.status).toBe(502);
  });

  it('says the status when a JSON error has no message', async () => {
    mockFetch({ '/api/config': json(500, { detail: 'x' }) });
    expect((await caught(get('/api/config'))).message).toBe('The server answered 500. Try again in a minute.');
  });

  it('says the portal is not reachable when fetch itself fails', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')));
    const err = await caught(get('/api/config'));
    expect(err.message).toBe('The portal is not reachable. Check your connection.');
    expect(err.status).toBe(0);
  });
});

describe('send', () => {
  it('posts JSON with X-Portal, which the server asks of every write', async () => {
    const { calls } = mockFetch({ 'POST /api/signin': { mailed: true } });
    await expect(send('POST', '/api/signin', { email: 'alice@example.edu' })).resolves.toEqual({ mailed: true });
    expect(calls[0]).toMatchObject({
      method: 'POST',
      path: '/api/signin',
      headers: { 'X-Portal': '1', 'Content-Type': 'application/json', Accept: 'application/json' },
      body: { email: 'alice@example.edu' },
    });
  });

  it('sends no body when there is none, with the cookie', async () => {
    const fetch = vi.fn().mockResolvedValue(json(200, {}));
    vi.stubGlobal('fetch', fetch);
    await send('POST', '/api/signout');
    const init = fetch.mock.calls[0]![1] as RequestInit;
    expect(init.body).toBeUndefined();
    expect(init.credentials).toBe('same-origin');
  });

  it('answers undefined for 204 No Content', async () => {
    mockFetch({ 'DELETE /api/drafts/d1': new Response(null, { status: 204 }) });
    await expect(send('DELETE', '/api/drafts/d1')).resolves.toBeUndefined();
  });

  it('uses PUT and DELETE as asked', async () => {
    const { calls } = mockFetch({ 'PUT /api/x': {}, 'DELETE /api/x': {} });
    await send('PUT', '/api/x', { a: 1 });
    await send('DELETE', '/api/x');
    expect(calls.map((c) => c.method)).toEqual(['PUT', 'DELETE']);
  });

  it('turns an error answer into an ApiError', async () => {
    mockFetch({ 'POST /api/requests': json(400, { error: '"Copies" is at most 50' }) });
    const err = await caught(send('POST', '/api/requests', {}));
    expect(err.message).toBe('"Copies" is at most 50');
    expect(err.status).toBe(400);
  });

  it('says the portal is not reachable when fetch fails', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('offline')));
    const err = await caught(send('POST', '/api/requests', {}));
    expect(err.message).toBe('The portal is not reachable. Check your connection.');
    expect(err.status).toBe(0);
  });
});

describe('upload', () => {
  beforeEach(() => {
    mockXHR();
  });

  const file = new File(['solid part'], 'my part #1.stl');

  it('PUTs the file itself as a draft, named in a header', async () => {
    const job = upload(file, () => {});
    const xhr = FakeXHR.all[0]!;
    expect(xhr.method).toBe('PUT');
    expect(xhr.url).toBe('/api/drafts');
    expect(xhr.headers).toEqual({
      'X-File-Name': 'my%20part%20%231.stl',
      'X-Portal': '1',
      'Content-Type': 'application/octet-stream',
    });
    expect(xhr.sent).toBe(file);
    xhr.respond(201, { id: 'd1', name: 'my part #1.stl', size: 10, sha256: 'abc' });
    await expect(job.done).resolves.toEqual({ id: 'd1', name: 'my part #1.stl', size: 10, sha256: 'abc' });
  });

  it('tells progress from 0 to 1 when the length is known', () => {
    const onProgress = vi.fn();
    upload(file, onProgress);
    const xhr = FakeXHR.all[0]!;
    xhr.progress(25, 100);
    xhr.progress(5, 0, false);
    xhr.progress(100, 100);
    expect(onProgress.mock.calls).toEqual([[0.25], [1]]);
  });

  it('rejects with the server’s error', async () => {
    const job = upload(file, () => {});
    FakeXHR.all[0]!.respond(413, { error: 'the file is larger than 50 MiB' });
    const err = await caught(job.done);
    expect(err).toBeInstanceOf(ApiError);
    expect(err.message).toBe('the file is larger than 50 MiB');
    expect(err.status).toBe(413);
  });

  it('rejects with the status when the answer is not JSON', async () => {
    const job = upload(file, () => {});
    FakeXHR.all[0]!.respond(502, '<html>Bad gateway</html>');
    const err = await caught(job.done);
    expect(err.message).toBe('The upload failed (502).');
    expect(err.status).toBe(502);
  });

  it('rejects when the connection breaks', async () => {
    const job = upload(file, () => {});
    FakeXHR.all[0]!.fail();
    const err = await caught(job.done);
    expect(err.message).toBe('The upload broke off. Check your connection.');
    expect(err.status).toBe(0);
  });

  it('can be aborted, rejecting with status -1', async () => {
    const job = upload(file, () => {});
    job.abort();
    expect(FakeXHR.all[0]!.aborted).toBe(true);
    const err = await caught(job.done);
    expect(err.message).toBe('aborted');
    expect(err.status).toBe(-1);
  });
});
