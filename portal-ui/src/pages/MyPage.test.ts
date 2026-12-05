import { render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it } from 'vitest';

import type { Config } from '../lib/types';
import { deferred, json, mockFetch } from '../test/fetch';
import { config, publicView } from '../test/fixtures';
import { withToaster } from '../test/render';
import MyPage from './MyPage.svelte';

const signedOut = { email: '', requests: [] };

function my(mine: unknown = signedOut, over: Partial<Config> = {}, routes: Record<string, unknown> = {}) {
  const net = mockFetch({ '/api/my': mine, ...routes });
  withToaster();
  const result = render(MyPage, { config: config(over) });
  return { ...result, ...net, user: userEvent.setup() };
}

afterEach(() => {
  window.history.replaceState({}, '', '/');
});

describe('MyPage: signing in', () => {
  it('shows placeholders while it asks who is signed in', async () => {
    const answer = deferred<unknown>();
    const { container } = my(() => answer.promise);
    expect(screen.getByRole('heading', { name: 'My requests' })).toBeInTheDocument();
    expect(container.querySelectorAll('[data-slot="skeleton"]')).toHaveLength(2);
    answer.resolve(signedOut);
    expect(await screen.findByText('Sign in by e-mail')).toBeInTheDocument();
    expect(container.querySelector('[data-slot="skeleton"]')).not.toBeInTheDocument();
  });

  it('offers to send a sign-in link to someone not signed in', async () => {
    my();
    expect(await screen.findByText('Sign in by e-mail')).toBeInTheDocument();
    expect(screen.getByText('We send you a link that signs you in on this device. It works once, for 20 minutes.')).toBeInTheDocument();
    expect(screen.getByLabelText('E-mail')).toHaveValue('');
    expect(screen.queryByRole('button', { name: 'Sign out' })).not.toBeInTheDocument();
  });

  it('names the allowed domains', async () => {
    my(signedOut, { allowed_domains: ['example.edu'] });
    expect(await screen.findByLabelText('E-mail')).toHaveAccessibleDescription('Your @example.edu address.');
  });

  it('wants an address before it sends', async () => {
    const { user, of } = my();
    await user.click(await screen.findByRole('button', { name: 'Send me a link' }));
    expect(screen.getByLabelText('E-mail')).toHaveAccessibleDescription('Your e-mail address is missing.');
    expect(of('POST', '/api/signin')).toHaveLength(0);
  });

  it('sends the link and says to check the mail', async () => {
    const { user, of } = my(signedOut, {}, { 'POST /api/signin': { mailed: true } });
    await user.type(await screen.findByLabelText('E-mail'), ' alice@example.edu ');
    await user.click(screen.getByRole('button', { name: 'Send me a link' }));
    expect(await screen.findByText('Check your e-mail')).toBeInTheDocument();
    expect(screen.getByText(/If\s+alice@example\.edu\s+may use the portal, a sign-in link is on its way\./)).toBeInTheDocument();
    const call = of('POST', '/api/signin')[0]!;
    expect(call.body).toEqual({ email: 'alice@example.edu' });
    expect(call.headers['X-Portal']).toBe('1');
    expect(screen.queryByRole('button', { name: 'Send me a link' })).not.toBeInTheDocument();
  });

  it('hands over the link itself when no mail server is set up', async () => {
    const { user } = my(signedOut, { mail: false }, { 'POST /api/signin': { mailed: false, link: '/signin/abc123' } });
    await user.type(await screen.findByLabelText('E-mail'), 'alice@example.edu');
    await user.click(screen.getByRole('button', { name: 'Send me a link' }));
    expect(await screen.findByText('No mail server is set up')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Sign in' })).toHaveAttribute('href', '/signin/abc123');
  });

  it('shows why the link was not sent', async () => {
    const { user } = my(signedOut, {}, { 'POST /api/signin': json(429, { error: 'too many sign-in links asked for. Wait ten minutes' }) });
    await user.type(await screen.findByLabelText('E-mail'), 'alice@example.edu');
    await user.click(screen.getByRole('button', { name: 'Send me a link' }));
    await waitFor(() => expect(screen.getByLabelText('E-mail')).toHaveAccessibleDescription('too many sign-in links asked for. Wait ten minutes'));
    expect(screen.getByRole('button', { name: 'Send me a link' })).toBeEnabled();
  });

  it('shows that it is sending', async () => {
    const answer = deferred<unknown>();
    const { user } = my(signedOut, { email: 'alice@example.edu' }, { 'POST /api/signin': () => answer.promise });
    expect(await screen.findByLabelText('E-mail')).toHaveValue('alice@example.edu');
    await user.click(screen.getByRole('button', { name: 'Send me a link' }));
    expect(screen.getByRole('button', { name: 'Send me a link' })).toHaveAttribute('aria-busy', 'true');
    answer.resolve({ mailed: true });
    expect(await screen.findByText('Check your e-mail')).toBeInTheDocument();
  });

  it('says an expired sign-in link no longer works', async () => {
    window.history.replaceState({}, '', '/my?signin=expired');
    my();
    expect(await screen.findByText('That sign-in link no longer works. Ask for a new one.')).toBeInTheDocument();
  });

  it('does not warn without an expired link', async () => {
    my();
    await screen.findByText('Sign in by e-mail');
    expect(screen.queryByText(/no longer works/)).not.toBeInTheDocument();
  });

  it('shows an error when it cannot ask', async () => {
    my(json(500, { error: 'The portal is down for maintenance.' }));
    expect(await screen.findByText('The portal is down for maintenance.')).toBeInTheDocument();
    expect(screen.queryByText('Sign in by e-mail')).not.toBeInTheDocument();
  });
});

describe('MyPage: my requests', () => {
  it('says there are none yet and links to the form', async () => {
    my({ email: 'alice@example.edu', requests: [] });
    expect(await screen.findByRole('heading', { name: 'No requests yet' })).toBeInTheDocument();
    expect(screen.getByText('Requests sent from alice@example.edu show up here.')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Send a request' })).toHaveAttribute('href', '/');
  });

  it('lists each request with its label, title, status, date, files and progress', async () => {
    my({
      email: 'alice@example.edu',
      requests: [
        publicView({ id: 'req-1', label: 'PR-0042', title: 'Camera mount', status: 'printing', status_label: 'Printing', printed: 1, total: 2 }),
        publicView({ id: 'req-2', label: 'PR-0040', title: 'Gear set', status: 'completed', status_label: 'Completed', files: [] }),
      ],
    });
    expect(await screen.findByText('Signed in as alice@example.edu.')).toBeInTheDocument();
    const links = screen.getAllByRole('link');
    expect(links.map((a) => a.getAttribute('href'))).toEqual(['/my/req-1', '/my/req-2']);

    const first = links[0]!;
    expect(first).toHaveTextContent('PR-0042');
    expect(first).toHaveTextContent('Camera mount');
    expect(within(first).getByText('Printing')).toHaveAttribute('data-variant', 'default');
    expect(first).toHaveTextContent('1 file(s)');
    expect(first).toHaveTextContent('1/2 printed');
    expect(within(first).getByRole('progressbar', { name: 'Printed parts' })).toHaveAttribute('aria-valuenow', '1');
    expect(first).toHaveTextContent(/2026/);

    const second = links[1]!;
    expect(within(second).getByText('Completed')).toHaveAttribute('data-variant', 'success');
    expect(second).toHaveTextContent('0 file(s)');
    expect(within(second).queryByRole('progressbar')).not.toBeInTheDocument();
  });

  it('takes a missing list as none', async () => {
    my({ email: 'alice@example.edu', requests: null });
    expect(await screen.findByRole('heading', { name: 'No requests yet' })).toBeInTheDocument();
  });

  it('signs out and offers the sign-in again', async () => {
    const { user, of } = my({ email: 'alice@example.edu', requests: [publicView()] }, {}, { 'POST /api/signout': new Response(null, { status: 204 }) });
    await user.click(await screen.findByRole('button', { name: 'Sign out' }));
    expect(await screen.findByText('Sign in by e-mail')).toBeInTheDocument();
    expect(of('POST', '/api/signout')).toHaveLength(1);
    expect(await screen.findByText('Signed out')).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: /Camera mount/ })).not.toBeInTheDocument();
  });

  it('signs out here even when the server cannot be reached', async () => {
    const { user } = my({ email: 'alice@example.edu', requests: [] }, {}, { 'POST /api/signout': json(500, { error: 'down' }) });
    await user.click(await screen.findByRole('button', { name: 'Sign out' }));
    expect(await screen.findByText('Sign in by e-mail')).toBeInTheDocument();
  });
});
