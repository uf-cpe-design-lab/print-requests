import { render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it } from 'vitest';

import App from './App.svelte';
import { deferred, json, mockFetch } from './test/fetch';
import { config, formSpec, publicView } from './test/fixtures';

function app(path: string, routes: Record<string, unknown> = {}) {
  window.history.replaceState({}, '', path);
  const net = mockFetch({ '/api/config': config(), '/api/my': { email: '', requests: [] }, ...routes });
  return { ...render(App), ...net };
}

const current = () => within(screen.getByRole('navigation', { name: 'Portal' })).queryByRole('link', { current: 'page' });

afterEach(() => {
  window.history.replaceState({}, '', '/');
});

describe('App: loading the portal', () => {
  it('shows placeholders until the config arrives', async () => {
    const answer = deferred<unknown>();
    const { container } = app('/', { '/api/config': () => answer.promise });
    expect(container.querySelector('[aria-busy="true"]')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Print requests' })).toBeInTheDocument();
    answer.resolve(config());
    expect(await screen.findByRole('heading', { name: 'Request a 3D print' })).toBeInTheDocument();
    expect(container.querySelector('[aria-busy="true"]')).not.toBeInTheDocument();
  });

  it('puts the service name and contact in the frame', async () => {
    app('/');
    expect(await screen.findByRole('link', { name: 'Example Makerspace' })).toBeInTheDocument();
    expect(screen.getByRole('contentinfo')).toHaveTextContent('prints@example.edu');
  });

  it('says the portal could not load', async () => {
    app('/', { '/api/config': json(503, { error: 'Prusa Connect is not reachable.' }) });
    expect(await screen.findByText('The portal could not load')).toBeInTheDocument();
    expect(screen.getByText('Prusa Connect is not reachable.')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Print requests' })).toBeInTheDocument();
  });
});

describe('App: the tab title', () => {
  it('is the form’s title', async () => {
    app('/');
    await waitFor(() => expect(document.title).toBe('Request a 3D print'));
  });

  it('is "<service_name> print requests" when the form has no title', async () => {
    app('/', { '/api/config': config({ form: formSpec({ title: '' }) }) });
    await waitFor(() => expect(document.title).toBe('Example Makerspace print requests'));
  });
});

describe('App: routing', () => {
  it('shows the request form at /', async () => {
    app('/');
    expect(await screen.findByRole('heading', { level: 1, name: 'Request a 3D print' })).toBeInTheDocument();
    expect(current()).toHaveTextContent('New request');
  });

  it.each(['/my', '/my/'])('shows my requests at %s', async (path) => {
    app(path);
    expect(await screen.findByText('Sign in by e-mail')).toBeInTheDocument();
    expect(screen.getByRole('heading', { level: 1, name: 'My requests' })).toBeInTheDocument();
    expect(current()).toHaveTextContent('My requests');
  });

  it('shows a request by its tracking link at /r/<secret>', async () => {
    const { calls } = app('/r/s3cret', { '/api/track/s3cret': publicView() });
    expect(await screen.findByRole('heading', { level: 1, name: 'Camera mount' })).toBeInTheDocument();
    expect(calls.map((c) => c.path)).toContain('/api/track/s3cret');
    expect(current()).toBeNull();
  });

  it('shows a signed-in requester’s request at /my/<id>', async () => {
    const { calls } = app('/my/req-1', { '/api/my/req-1': json(404, { error: 'Not yours.' }) });
    expect(await screen.findByText('This request is not here')).toBeInTheDocument();
    expect(calls.map((c) => c.path)).toContain('/api/my/req-1');
    expect(screen.getByRole('link', { name: 'See your requests' })).toBeInTheDocument();
  });

  it.each(['/nothing', '/r/a/b', '/my/a/b'])('says there is no page at %s', async (path) => {
    app(path);
    expect(await screen.findByText('No page here')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Go to the request form' })).toHaveAttribute('href', '/');
  });
});
