import { render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import type { PublicBed, PublicView } from '../lib/types';
import { deferred, json, mockFetch } from '../test/fetch';
import { publicView } from '../test/fixtures';
import { withToaster } from '../test/render';
import TrackPage from './TrackPage.svelte';

const API = '/api/track/s3cret';
const MESH = { vertices: [0, 0, 0, 1, 0, 0, 0, 1, 0], triangles: [0, 1, 2], parts: [], bounds: { x: 1, y: 1, z: 1 }, simplified: false, triangles_total: 1 };

function track(view: PublicView | Response | (() => unknown) = publicView(), opts: { signedIn?: boolean; api?: string; routes?: Record<string, unknown> } = {}) {
  const api = opts.api ?? API;
  const net = mockFetch({ [api]: view, [`${api}/files/f1/mesh`]: MESH, ...opts.routes });
  withToaster();
  const result = render(TrackPage, { api, signedIn: opts.signedIn ?? false });
  return { ...result, ...net };
}

const loaded = () => screen.findByRole('heading', { level: 1 });

/** The text of a key-value list row by its name. */
const row = (name: string) => screen.getAllByRole('term').find((dt) => dt.textContent?.trim() === name)?.nextElementSibling?.textContent?.trim();

const partsCard = () => screen.getByText('Parts', { selector: '[data-slot="card-title"], h2, h3, div' }).closest('[data-slot="card"]') as HTMLElement;

describe('TrackPage: loading', () => {
  it('shows placeholders, then the request, and names the tab after it', async () => {
    const answer = deferred<unknown>();
    const { container } = track(() => answer.promise);
    expect(container.querySelector('[data-slot="skeleton"]')).toBeInTheDocument();
    answer.resolve(publicView());
    expect(await loaded()).toHaveTextContent('Camera mount');
    expect(document.title).toBe('PR-0042 Camera mount');
    expect(screen.getByText(/^PR-0042 · sent /)).toBeInTheDocument();
  });

  it('says a tracking link does not work', async () => {
    track(json(404, { error: 'No request has this tracking link.' }));
    expect(await screen.findByText('This tracking link does not work')).toBeInTheDocument();
    expect(screen.getByText(/No request has this tracking link\./)).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'See your requests' })).not.toBeInTheDocument();
  });

  it('sends a signed-in requester back to their list', async () => {
    track(json(404, { error: 'Not found.' }), { signedIn: true, api: '/api/my/req-9' });
    expect(await screen.findByText('This request is not here')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'See your requests' })).toHaveAttribute('href', '/my');
  });
});

describe('TrackPage: status', () => {
  it.each([
    ['submitted', 'Submitted', 'secondary'],
    ['approved', 'Approved', 'info'],
    ['printing', 'Printing', 'default'],
    ['ready', 'Ready for pickup', 'success'],
    ['changes', 'Changes asked for', 'warning'],
    ['rejected', 'Rejected', 'destructive'],
    ['canceled', 'Canceled', 'outline'],
  ])('shows %s as "%s" in the %s colour', async (status, label, variant) => {
    track(publicView({ status, status_label: label }));
    await loaded();
    const badge = screen.getByText(label, { selector: '[data-slot="badge"]' });
    expect(badge).toHaveAttribute('data-variant', variant);
  });

  it('asks an unconfirmed requester to open the e-mailed link', async () => {
    track(publicView({ status: 'unconfirmed', status_label: 'Waiting for your confirmation' }));
    await loaded();
    expect(screen.getByText('Open the link we e-mailed you to send this request.')).toBeInTheDocument();
  });

  it('does not ask a confirmed requester', async () => {
    track();
    await loaded();
    expect(screen.queryByText(/Open the link we e-mailed you/)).not.toBeInTheDocument();
  });

  it('shows how many parts are printed', async () => {
    track(publicView({ printed: 2, total: 3 }));
    await loaded();
    expect(screen.getByText('2 of 3 printed')).toBeInTheDocument();
    const bar = screen.getByRole('progressbar', { name: 'Printed parts' });
    expect(bar).toHaveAttribute('aria-valuenow', '2');
    expect(bar).toHaveAttribute('aria-valuemax', '3');
  });

  it('shows no progress before there are parts', async () => {
    track();
    await loaded();
    expect(screen.queryByRole('progressbar', { name: 'Printed parts' })).not.toBeInTheDocument();
  });
});

describe('TrackPage: the request', () => {
  it('lists the requester and their answers', async () => {
    track();
    await loaded();
    expect(row('Name')).toBe('Alice Example');
    expect(row('E-mail')).toBe('alice@example.edu');
    expect(row('Team or project')).toBe('Team 7');
  });

  it.each([
    [{ state: 'done', seconds: 7200, grams: 120 }, '2 h · 120 g'],
    [{ state: 'manual', seconds: 600, grams: 1500 }, '10 min · 1.50 kg'],
    [{ state: 'pending' }, 'Estimating…'],
    [{ state: 'failed', detail: 'Without lid.3mf.' }, 'Without lid.3mf.'],
  ] as const)('shows the estimate %o as "%s"', async (estimate, text) => {
    track(publicView({ estimate: { ...estimate, at: '2026-11-30T10:00:00Z' } }));
    await loaded();
    expect(screen.getByText('Estimate').nextElementSibling).toHaveTextContent(text);
  });
});

describe('TrackPage: parts', () => {
  it('says when there are no parts yet', async () => {
    track();
    await loaded();
    expect(screen.getByText('No parts yet.')).toBeInTheDocument();
  });

  it('lists each part and copy with its material and status colour', async () => {
    track(
      publicView({
        parts: [
          { name: 'mount.stl', copy: 1, status: 'printed', materials: ['Prusament PLA Prusa Orange', 'No preference'] },
          { name: 'mount.stl', copy: 2, status: 'printing', materials: ['Prusament PLA Prusa Orange'] },
          { name: 'lid.3mf', copy: 1, status: 'scheduled', materials: [] },
          { name: 'clip.stl', copy: 1, status: 'checking', materials: [] },
          { name: 'tab.stl', copy: 1, status: 'not printed', materials: [] },
          { name: 'peg.stl', copy: 1, status: 'waiting', materials: [] },
        ],
      }),
    );
    await loaded();
    const items = within(partsCard()).getAllByRole('listitem');
    expect(items.map((li) => li.querySelector('span span')?.textContent)).toEqual([
      'mount.stl',
      'mount.stl · copy 2',
      'lid.3mf',
      'clip.stl',
      'tab.stl',
      'peg.stl',
    ]);
    expect(items[0]).toHaveTextContent('Prusament PLA Prusa Orange');
    expect(items[0]).not.toHaveTextContent('No preference');
    const variants = items.map((li) => {
      const badge = li.querySelector('[data-slot="badge"]')!;
      return [badge.textContent?.trim(), badge.getAttribute('data-variant')];
    });
    expect(variants).toEqual([
      ['printed', 'success'],
      ['printing', 'default'],
      ['scheduled', 'info'],
      ['checking', 'warning'],
      ['not printed', 'outline'],
      ['waiting', 'secondary'],
    ]);
  });

  const bed = (over: Partial<PublicBed>): PublicBed => ({ status: 'sliced', parts: 1, ahead: 0, ...over });

  it.each([
    [bed({ status: 'printing', seconds: 5400, grams: 42, parts: 3 }), 'Printing now: the plate prints in 1 h 30 min, 42 g with 3 parts.'],
    [bed({ status: 'sending', seconds: 600 }), 'Printing now: the plate prints in 10 min.'],
    [bed({ status: 'finished', seconds: 600 }), 'The plate finished; staff are checking it.'],
    [bed({ seconds: 3600, grams: 10, ahead: 0 }), 'Sliced: the plate prints in 1 h, 10 g. It is next for a free printer.'],
    [bed({ seconds: 3600, ahead: 1 }), 'Sliced: the plate prints in 1 h. 1 plate wait before it.'],
    [bed({ seconds: 3600, ahead: 3, parts: 2 }), 'Sliced: the plate prints in 1 h with 2 parts. 3 plates wait before it.'],
    [bed({ ahead: 2 }), 'Sliced: the plate is sliced. 2 plates wait before it.'],
  ])('says where its plate is: %o', async (b, text) => {
    track(publicView({ parts: [{ name: 'mount.stl', copy: 1, status: 'scheduled', materials: [], bed: b }] }));
    await loaded();
    expect(screen.getByText(text)).toBeInTheDocument();
  });
});

describe('TrackPage: files', () => {
  it('lists each file with its size, settings and estimate, and previews models', async () => {
    const view = publicView();
    view.files.push({ id: 'f2', name: 'clip.step', size: 3 * 1024 * 1024, added_at: '2026-11-30T10:00:00Z', estimate: { state: 'failed', detail: 'No automatic estimate for this kind of file.', at: '' } });
    const { calls } = track(view);
    await loaded();
    expect(screen.getByText('mount.stl')).toBeInTheDocument();
    expect(screen.getByText('2 KB')).toBeInTheDocument();
    expect(row('Material')).toBe('Prusament PLA Prusa Orange');
    expect(row('Copies')).toBe('2');
    expect(screen.getByText('Estimate: 1 h 30 min · 42 g')).toBeInTheDocument();
    expect(screen.getByText('3.0 MB')).toBeInTheDocument();
    expect(screen.getByText('Estimate: No automatic estimate for this kind of file.')).toBeInTheDocument();
    await waitFor(() => expect(calls.map((c) => c.path)).toContain(`${API}/files/f1/mesh`));
    expect(calls.filter((c) => c.path.includes('/files/f2/'))).toHaveLength(0);
  });
});

describe('TrackPage: camera', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'Date'] });
    vi.setSystemTime(new Date('2026-12-05T12:00:00Z'));
  });

  afterEach(() => {
    vi.useRealTimers();
    Reflect.deleteProperty(document, 'hidden');
  });

  const snapshot = () => screen.getByRole('img', { name: 'The printer printing your part' });

  it('is not shown while nothing prints', async () => {
    track();
    await loaded();
    expect(screen.queryByText('Printing now')).not.toBeInTheDocument();
    expect(screen.queryByRole('img', { name: 'The printer printing your part' })).not.toBeInTheDocument();
  });

  it('shows the printer’s snapshot and takes a new one every 20 s', async () => {
    track(publicView({ status: 'printing', camera: true, printer: 'Printer A' }));
    await loaded();
    const first = snapshot().getAttribute('src');
    expect(first).toBe(`${API}/camera?t=${Date.parse('2026-12-05T12:00:00Z')}`);
    expect(screen.getByText('Snapshot from Printer A, taken just now. It refreshes every 20 s.')).toBeInTheDocument();

    vi.advanceTimersByTime(5000);
    await waitFor(() => expect(screen.getByText(/taken 5 s ago/)).toBeInTheDocument());
    expect(snapshot()).toHaveAttribute('src', first);

    vi.advanceTimersByTime(15000);
    await waitFor(() => expect(snapshot()).toHaveAttribute('src', `${API}/camera?t=${Date.parse('2026-12-05T12:00:20Z')}`));
    expect(screen.getByText(/taken just now/)).toBeInTheDocument();

    vi.advanceTimersByTime(20000);
    await waitFor(() => expect(snapshot()).toHaveAttribute('src', `${API}/camera?t=${Date.parse('2026-12-05T12:00:40Z')}`));
  });

  it('says "the printer" when it does not know which', async () => {
    track(publicView({ camera: true }));
    await loaded();
    expect(screen.getByText(/^Snapshot from the printer, /)).toBeInTheDocument();
  });

  it('does not refresh while the tab is hidden, and catches up when it shows again', async () => {
    track(publicView({ camera: true }));
    await loaded();
    const first = snapshot().getAttribute('src');
    Object.defineProperty(document, 'hidden', { configurable: true, get: () => true });
    vi.advanceTimersByTime(45000);
    await waitFor(() => expect(screen.getByText(/taken 45 s ago/)).toBeInTheDocument());
    expect(snapshot()).toHaveAttribute('src', first);
    Reflect.deleteProperty(document, 'hidden');
    vi.advanceTimersByTime(1000);
    await waitFor(() => expect(snapshot().getAttribute('src')).not.toBe(first));
  });

  it('takes a new snapshot on request', async () => {
    track(publicView({ camera: true }));
    await loaded();
    vi.advanceTimersByTime(7000);
    await waitFor(() => expect(screen.getByText(/taken 7 s ago/)).toBeInTheDocument());
    screen.getByRole('button', { name: 'Take a new snapshot' }).click();
    await waitFor(() => expect(snapshot()).toHaveAttribute('src', `${API}/camera?t=${Date.parse('2026-12-05T12:00:07Z')}`));
    expect(screen.getByText(/taken just now/)).toBeInTheDocument();
  });

  it('reloads the request every 30 s, and not while hidden', async () => {
    const { of } = track(publicView({ camera: true }));
    await loaded();
    expect(of('GET', API).filter((c) => c.path === API)).toHaveLength(1);
    vi.advanceTimersByTime(30000);
    await waitFor(() => expect(of('GET', API).filter((c) => c.path === API)).toHaveLength(2));
    Object.defineProperty(document, 'hidden', { configurable: true, get: () => true });
    vi.advanceTimersByTime(30000);
    expect(of('GET', API).filter((c) => c.path === API)).toHaveLength(2);
  });

  it('stops its timers when it leaves the page', async () => {
    const { unmount, of } = track(publicView({ camera: true }));
    await loaded();
    unmount();
    vi.advanceTimersByTime(60000);
    expect(of('GET', API).filter((c) => c.path === API)).toHaveLength(1);
  });
});

describe('TrackPage: conversation', () => {
  const timeline = publicView({
    timeline: [
      { at: '2026-11-30T10:00:00Z', from: 'system', kind: 'status', text: 'Request sent.' },
      { at: '2026-11-30T11:00:00Z', from: 'staff', kind: 'comment', text: 'Can we print it in black?' },
      { at: '2026-11-30T12:00:00Z', from: 'you', kind: 'comment', text: 'Yes, black is fine.' },
    ],
  });

  it('shows the messages and updates, who each is from, in their own style', async () => {
    track(timeline);
    await loaded();
    const items = screen.getAllByText(/^(You|Staff|Update) · /);
    expect(items.map((el) => el.textContent?.split(' · ')[0])).toEqual(['Update', 'Staff', 'You']);
    expect(screen.getByText('Request sent.')).toHaveClass('border-dashed');
    expect(screen.getByText('Can we print it in black?')).toHaveClass('bg-accent');
    expect(screen.getByText('Yes, black is fine.')).toHaveClass('bg-primary');
    expect(screen.getByText('Yes, black is fine.').closest('li')).toHaveClass('items-end');
  });

  it('replies to staff and shows the conversation the server answers', async () => {
    const after = publicView({
      timeline: [...timeline.timeline, { at: '2026-11-30T13:00:00Z', from: 'you', kind: 'comment', text: 'Thanks!' }],
    });
    const { of } = track(timeline, { routes: { [`POST ${API}/comments`]: after } });
    await loaded();
    const user = userEvent.setup();
    const box = screen.getByRole('textbox', { name: 'Write to staff' });
    const send = screen.getByRole('button', { name: 'Send' });
    expect(send).toBeDisabled();
    await user.type(box, '   ');
    expect(send).toBeDisabled();
    await user.clear(box);
    await user.type(box, '  Thanks!  ');
    await user.click(send);
    expect(await screen.findByText('Thanks!')).toBeInTheDocument();
    expect(of('POST', `${API}/comments`)[0]!.body).toEqual({ text: 'Thanks!' });
    expect(of('POST', `${API}/comments`)[0]!.headers['X-Portal']).toBe('1');
    expect(box).toHaveValue('');
    expect(await screen.findByText('Sent')).toBeInTheDocument();
  });

  it('keeps the message and says why it was not sent', async () => {
    track(timeline, { routes: { [`POST ${API}/comments`]: json(429, { error: 'Too many messages. Wait a few minutes.' }) } });
    await loaded();
    const user = userEvent.setup();
    await user.type(screen.getByRole('textbox', { name: 'Write to staff' }), 'Hello');
    await user.click(screen.getByRole('button', { name: 'Send' }));
    expect(await screen.findByText('Too many messages. Wait a few minutes.')).toBeInTheDocument();
    expect(screen.getByRole('textbox', { name: 'Write to staff' })).toHaveValue('Hello');
  });

  it.each(['canceled', 'picked_up', 'completed', 'rejected'])('takes no more messages once %s', async (status) => {
    track(publicView({ status, status_label: status }));
    await loaded();
    expect(screen.queryByRole('textbox', { name: 'Write to staff' })).not.toBeInTheDocument();
  });

  it('takes messages while staff ask for changes', async () => {
    track(publicView({ status: 'changes', status_label: 'Changes asked for' }));
    await loaded();
    expect(screen.getByRole('textbox', { name: 'Write to staff' })).toBeInTheDocument();
  });
});

describe('TrackPage: canceling', () => {
  it('offers no cancel when the request can no longer be canceled', async () => {
    track();
    await loaded();
    expect(screen.queryByRole('button', { name: 'Cancel request' })).not.toBeInTheDocument();
  });

  it('cancels after the requester confirms', async () => {
    const { of } = track(publicView({ can_cancel: true }), {
      routes: { [`POST ${API}/cancel`]: publicView({ status: 'canceled', status_label: 'Canceled', can_cancel: false }) },
    });
    await loaded();
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Cancel request' }));
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog).toHaveTextContent('Cancel this request?');
    expect(dialog).toHaveTextContent('Staff stop working on it. You can send a new request any time.');
    expect(of('POST', `${API}/cancel`)).toHaveLength(0);
    await user.click(within(dialog).getByRole('button', { name: 'Cancel the request' }));
    expect(await screen.findByText('The request is canceled')).toBeInTheDocument();
    expect(of('POST', `${API}/cancel`)).toHaveLength(1);
    expect(screen.getByText('Canceled', { selector: '[data-slot="badge"]' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Cancel request' })).not.toBeInTheDocument();
  });

  it('keeps the request when the requester backs out', async () => {
    const { of } = track(publicView({ can_cancel: true }));
    await loaded();
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Cancel request' }));
    const dialog = await screen.findByRole('alertdialog');
    await user.keyboard('{Escape}');
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(of('POST', `${API}/cancel`)).toHaveLength(0);
  });

  it('says why a cancel failed', async () => {
    track(publicView({ can_cancel: true }), { routes: { [`POST ${API}/cancel`]: json(409, { error: 'It is printing already.' }) } });
    await loaded();
    const user = userEvent.setup();
    await user.click(screen.getByRole('button', { name: 'Cancel request' }));
    await user.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Cancel the request' }));
    expect(await screen.findByText('It is printing already.')).toBeInTheDocument();
  });
});
