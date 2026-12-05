import { render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import type { Summary } from '../lib/types';
import { holdFakeApi, type FakeApi } from '../test/fake-api';
import { bed, candidate, part, summary } from '../test/fixtures';
import { choose, settle } from '../test/ui';
import RequestsPage from './requests-page.svelte';

const ROWS: Summary[] = [
  summary({ id: 'r1', label: 'PR-1', title: 'Shelf bracket', status: 'submitted', created_at: '2026-11-01T10:00:00Z' }),
  summary({
    id: 'r2',
    label: 'PR-2',
    title: 'Robot arm',
    name: 'Bob Example',
    email: 'bob@example.edu',
    group: 'Robotics club',
    status: 'changes',
    needed_by: '2099-01-10',
    created_at: '2026-11-03T10:00:00Z',
  }),
  summary({
    id: 'r3',
    label: 'PR-3',
    title: 'Gear set',
    name: 'Carol Example',
    email: 'carol@example.edu',
    group: '',
    status: 'printing',
    needed_by: '2099-01-05',
    total: 3,
    printed: 1,
    estimate: { state: 'done', seconds: 5400, grams: 41.6, at: '2026-11-03T10:00:00Z' },
    created_at: '2026-11-04T10:00:00Z',
  }),
  summary({ id: 'r4', label: 'PR-4', title: 'Name tag', status: 'ready', created_at: '2026-10-20T10:00:00Z', last_comment: 'Ready at the desk.' }),
  summary({ id: 'r5', label: 'PR-5', title: 'Old vase', status: 'completed', created_at: '2026-10-01T10:00:00Z' }),
  summary({ id: 'r6', label: 'PR-6', title: 'Unwanted', status: 'rejected', created_at: '2026-10-02T10:00:00Z' }),
  summary({ id: 'r7', label: 'PR-7', title: 'Not yet confirmed', status: 'unconfirmed', created_at: '2026-11-05T10:00:00Z' }),
  summary({
    id: 'r8',
    label: 'PR-8',
    title: 'Lamp shade',
    status: 'approved',
    created_at: '2026-11-06T10:00:00Z',
    estimate: { state: 'pending', at: '2026-11-06T10:00:00Z' },
  }),
];

const rowButtons = () => screen.queryAllByRole('button', { name: /^PR-\d/ });
const shownLabels = () => rowButtons().map((b) => b.textContent.trim().split(' ')[0]);
const chip = (label: string) => screen.getByRole('button', { name: new RegExp(`^${label.replace(/[&]/g, '\\$&')} \\d+$`) });
const tab = (name: string) => screen.getByRole('tab', { name: new RegExp(`^${name}`) });

describe('RequestsPage', () => {
  let api: FakeApi;

  beforeEach(() => {
    ({ api } = holdFakeApi());
    api.requests.mockResolvedValue({ requests: ROWS, statuses: [] });
  });

  afterEach(() => {
    Object.defineProperty(document, 'hidden', { configurable: true, value: false });
  });

  describe('tabs', () => {
    it('has the Requests, Beds, Form and Materials & setup tabs, Requests first', async () => {
      render(RequestsPage);
      await settle();

      expect(screen.getByRole('heading', { name: 'Print requests' })).toBeInTheDocument();
      const tabs = screen.getAllByRole('tab');
      expect(tabs.map((t) => t.querySelector('span')?.textContent)).toEqual(['Requests', 'Beds', 'Form', 'Materials & setup']);
      expect(tab('Requests')).toHaveAttribute('aria-selected', 'true');
    });

    it('puts New bed on the tab line of the Beds tab only, and opens the form from there', async () => {
      const user = userEvent.setup();
      render(RequestsPage);
      await settle();
      expect(screen.queryByRole('button', { name: 'New bed' })).toBeNull();

      await user.click(tab('Beds'));
      const button = await screen.findByRole('button', { name: 'New bed' });
      expect(button.parentElement).toContainElement(tab('Beds'));

      await user.click(button);
      expect(await screen.findByText('Each part shows the layer height, infill and supports its requester asked for.')).toBeInTheDocument();
      // While the form is open the button steps aside.
      expect(screen.queryByRole('button', { name: 'New bed' })).toBeNull();
    });

    it('draws the chosen tab and reads the requests again', async () => {
      const user = userEvent.setup();
      render(RequestsPage);
      await settle();
      expect(api.requests).toHaveBeenCalledOnce();

      await user.click(tab('Beds'));
      expect(tab('Beds')).toHaveAttribute('aria-selected', 'true');
      expect(await screen.findByRole('button', { name: 'New bed' })).toBeInTheDocument();
      expect(screen.queryByRole('searchbox', { name: 'Search the requests' })).toBeNull();
      expect(api.requests).toHaveBeenCalledTimes(2);

      await user.click(tab('Form'));
      expect(await screen.findByRole('button', { name: 'Export / import' })).toBeInTheDocument();

      await user.click(tab('Materials & setup'));
      expect(await screen.findByText('Portal and e-mail')).toBeInTheDocument();

      await user.click(tab('Requests'));
      expect(screen.getByRole('searchbox', { name: 'Search the requests' })).toBeInTheDocument();
    });

    it('counts the new requests on the Requests tab', async () => {
      render(RequestsPage);

      // New and changes asked are the ones to review.
      await waitFor(() => expect(within(tab('Requests')).getByText('2 new')).toBeInTheDocument());
      const badge = within(tab('Requests')).getByText('2 new');
      expect(badge).toHaveAttribute('title', 'New requests to review');
      // The tone of a new request, as its own badge on the board shows it.
      expect(badge).toHaveAttribute('data-variant', 'default');
    });

    it('counts the beds ready to send and the parts waiting on the Beds tab', async () => {
      api.beds.mockResolvedValue({
        beds: [
          bed({ id: 'b1', status: 'prepared', gcode: { name: 'bed-b1.bgcode', size: 1 } }),
          bed({ id: 'b2', status: 'prepared' }),
          bed({ id: 'b3', status: 'printing', gcode: { name: 'bed-b3.bgcode', size: 1 } }),
        ],
      });
      api.candidates.mockResolvedValue({
        candidates: [candidate(), candidate({ part: part({ id: 'p2' }) }), candidate({ part: part({ id: 'p3' }) })],
      });
      render(RequestsPage);

      await waitFor(() => expect(within(tab('Beds')).getByText('1 ready')).toBeInTheDocument());
      expect(within(tab('Beds')).getByText('1 ready')).toHaveAttribute('title', 'Beds sliced and ready to send to a printer');
      expect(within(tab('Beds')).getByText('3 waiting')).toHaveAttribute('title', 'Approved parts on no bed yet');
      expect(api.candidates).toHaveBeenCalledWith('');
    });

    it('shows no badges when nothing waits', async () => {
      api.requests.mockResolvedValue({ requests: [summary({ status: 'completed' })], statuses: [] });
      render(RequestsPage);
      await settle();

      expect(tab('Requests').textContent.trim()).toBe('Requests');
      expect(tab('Beds').textContent.trim()).toBe('Beds');
    });

    it('keeps the board when the beds cannot be read', async () => {
      api.beds.mockRejectedValue(new Error('beds down'));
      render(RequestsPage);
      await settle();

      expect(rowButtons()).toHaveLength(6);
      expect(screen.queryByText('beds down')).toBeNull();
    });
  });

  describe('the board', () => {
    it('stands a skeleton while the requests are read', () => {
      api.requests.mockReturnValue(new Promise(() => undefined));
      render(RequestsPage);

      expect(screen.getByLabelText('Reading the requests')).toBeInTheDocument();
    });

    it('says so when there are no requests', async () => {
      api.requests.mockResolvedValue({ requests: [], statuses: [] });
      render(RequestsPage);

      expect(await screen.findByRole('heading', { name: 'No requests yet' })).toBeInTheDocument();
      expect(screen.getByText('Requests people send from the portal land here.')).toBeInTheDocument();
    });

    it('draws each request’s state, requester, parts, deadline, estimate and last comment', async () => {
      render(RequestsPage);
      await settle();

      const gears = screen.getByRole('button', { name: /^PR-3/ });
      expect(within(gears).getByText('Gear set')).toBeInTheDocument();
      expect(within(gears).getByText('Printing')).toBeInTheDocument();
      expect(within(gears).getByText('Carol Example')).toBeInTheDocument();
      expect(within(gears).getByText('3 parts, 1 printed')).toBeInTheDocument();
      expect(within(gears).getByText('by 2099-01-05')).toBeInTheDocument();
      expect(within(gears).getByText('1 h 30 m · 42 g')).toBeInTheDocument();

      const arm = screen.getByRole('button', { name: /^PR-2/ });
      expect(within(arm).getByText('Bob Example · Robotics club')).toBeInTheDocument();
      expect(within(arm).getByText('Changes asked')).toBeInTheDocument();
      expect(within(arm).getByText('1 part')).toBeInTheDocument();

      expect(within(screen.getByRole('button', { name: /^PR-4/ })).getByText('Ready at the desk.')).toBeInTheDocument();
      expect(within(screen.getByRole('button', { name: /^PR-8/ })).getByText('estimating…')).toBeInTheDocument();
    });

    it('greys out a request waiting for its requester’s e-mail confirmation', async () => {
      render(RequestsPage);
      await settle();

      const waiting = screen.getByRole('button', { name: /^PR-7/ });
      expect(waiting).toHaveClass('opacity-60');
      expect(waiting).toHaveAttribute('title', 'The requester has not confirmed their e-mail address yet.');
      expect(within(waiting).getByText('Awaiting e-mail')).toBeInTheDocument();

      const confirmed = screen.getByRole('button', { name: /^PR-1/ });
      expect(confirmed).not.toHaveClass('opacity-60');
      expect(confirmed).not.toHaveAttribute('title');
    });

    it('lists an unconfirmed request as active, after those ready for pickup', async () => {
      api.requests.mockResolvedValue({
        requests: [
          summary({ id: 'u', label: 'PR-20', status: 'unconfirmed', created_at: '2026-10-01T00:00:00Z' }),
          summary({ id: 'r', label: 'PR-21', status: 'ready', created_at: '2026-11-20T00:00:00Z' }),
          summary({ id: 's', label: 'PR-22', status: 'submitted', created_at: '2026-11-21T00:00:00Z' }),
          summary({ id: 'p', label: 'PR-23', status: 'picked_up', created_at: '2026-09-01T00:00:00Z' }),
        ],
        statuses: [],
      });
      render(RequestsPage);
      await settle();

      expect(chip('Active')).toHaveTextContent('Active 3');
      expect(shownLabels()).toEqual(['PR-22', 'PR-21', 'PR-20']);
    });

    it('marks a deadline that has passed', async () => {
      api.requests.mockResolvedValue({
        requests: [summary({ id: 'late', needed_by: '2020-01-01' }), summary({ id: 'soon', label: 'PR-9', needed_by: '2099-01-01' })],
        statuses: [],
      });
      render(RequestsPage);
      await settle();

      expect(screen.getByText('by 2020-01-01')).toHaveClass('text-destructive-text');
      expect(screen.getByText('by 2099-01-01')).not.toHaveClass('text-destructive-text');
    });

    it('opens a request beside the list', async () => {
      const user = userEvent.setup();
      render(RequestsPage);
      await settle();

      expect(screen.getByRole('heading', { name: 'Choose a request' })).toBeInTheDocument();
      await user.click(screen.getByRole('button', { name: /^PR-2/ }));

      expect(screen.getByRole('button', { name: /^PR-2/ })).toHaveAttribute('aria-current', 'true');
      expect(screen.getByRole('button', { name: /^PR-1/ })).not.toHaveAttribute('aria-current');
      expect(screen.queryByRole('heading', { name: 'Choose a request' })).toBeNull();
      expect(api.request).toHaveBeenCalledWith('r2');
    });

    it('shows the problem when the requests cannot be read', async () => {
      api.requests.mockRejectedValue({ problem: { detail: 'The server is restarting.' } });
      render(RequestsPage);

      expect(await screen.findByText('The server is restarting.')).toBeInTheDocument();
      expect(screen.getByRole('heading', { name: 'No requests yet' })).toBeInTheDocument();
    });

    it('clears the problem once a read works again', async () => {
      vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
      api.requests.mockRejectedValueOnce(new Error('Offline'));
      render(RequestsPage);
      expect(await screen.findByText('Offline')).toBeInTheDocument();

      vi.advanceTimersByTime(20000);
      await waitFor(() => expect(screen.queryByText('Offline')).toBeNull());
      expect(rowButtons()).toHaveLength(6);
    });

    it('reads the requests again every 20 seconds while the page is visible', async () => {
      vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
      render(RequestsPage);
      await settle();
      expect(api.requests).toHaveBeenCalledTimes(1);

      vi.advanceTimersByTime(19999);
      expect(api.requests).toHaveBeenCalledTimes(1);
      vi.advanceTimersByTime(1);
      expect(api.requests).toHaveBeenCalledTimes(2);
      expect(api.beds).toHaveBeenCalledTimes(2);

      Object.defineProperty(document, 'hidden', { configurable: true, value: true });
      vi.advanceTimersByTime(20000);
      expect(api.requests).toHaveBeenCalledTimes(2);
    });

    it('stops reading once it leaves the page', async () => {
      vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
      const { unmount } = render(RequestsPage);
      await settle();
      unmount();

      vi.advanceTimersByTime(60000);
      expect(api.requests).toHaveBeenCalledTimes(1);
    });
  });

  describe('filters', () => {
    it('shows the active requests by default, with the counts of each filter', async () => {
      render(RequestsPage);
      await settle();

      const chips = ['All', 'Active', 'To review', 'Approved & printing', 'Ready for pickup', 'Closed'].map(chip);
      expect(chips.map((c) => c.textContent.trim())).toEqual([
        // Each chip counts the rows it lists, unconfirmed ones included.
        'All 8',
        'Active 6',
        'To review 2',
        'Approved & printing 2',
        'Ready for pickup 1',
        'Closed 2',
      ]);
      expect(chip('Active')).toHaveAttribute('aria-pressed', 'true');
      for (const other of chips.filter((c) => c !== chip('Active'))) expect(other).toHaveAttribute('aria-pressed', 'false');
      expect(shownLabels()).toEqual(['PR-1', 'PR-2', 'PR-8', 'PR-3', 'PR-4', 'PR-7']);
    });

    it('lists every request, the unconfirmed ones too, under All', async () => {
      const user = userEvent.setup();
      render(RequestsPage);
      await settle();

      await user.click(chip('All'));

      expect(chip('All')).toHaveAttribute('aria-pressed', 'true');
      expect(rowButtons()).toHaveLength(8);
    });

    it.each([
      ['Active', ['PR-1', 'PR-2', 'PR-8', 'PR-3', 'PR-4', 'PR-7']],
      ['To review', ['PR-1', 'PR-2']],
      ['Approved & printing', ['PR-8', 'PR-3']],
      ['Ready for pickup', ['PR-4']],
      ['Closed', ['PR-5', 'PR-6']],
    ])('narrows the list to %s', async (label, labels) => {
      const user = userEvent.setup();
      render(RequestsPage);
      await settle();

      await user.click(chip(label));

      expect(chip(label)).toHaveAttribute('aria-pressed', 'true');
      expect(chip('All')).toHaveAttribute('aria-pressed', 'false');
      for (const other of ['Active', 'To review', 'Closed'].filter((l) => l !== label)) {
        expect(chip(other)).toHaveAttribute('aria-pressed', 'false');
      }
      expect(shownLabels()).toEqual(labels);
    });

    it('says so when no request is in the chosen state, and clears the filter', async () => {
      const user = userEvent.setup();
      api.requests.mockResolvedValue({ requests: [summary({ status: 'submitted' })], statuses: [] });
      render(RequestsPage);
      await settle();

      await user.click(chip('Closed'));
      expect(screen.getByRole('heading', { name: 'Nothing here' })).toBeInTheDocument();
      expect(screen.getByText('No request is in this state.')).toBeInTheDocument();

      await user.click(screen.getByRole('button', { name: 'Clear search and filters' }));
      expect(chip('All')).toHaveAttribute('aria-pressed', 'true');
      expect(rowButtons()).toHaveLength(1);
    });
  });

  describe('search', () => {
    const search = () => screen.getByRole('searchbox', { name: 'Search the requests' });

    it.each([
      ['a label', 'pr-5', ['PR-5']],
      ['a label, among the active ones', 'pr-4', ['PR-4']],
      ['a title', 'ROBOT', ['PR-2']],
      ['a name', 'carol', ['PR-3']],
      ['an e-mail address', 'bob@example', ['PR-2']],
      ['a group', 'robotics', ['PR-2']],
    ])('finds a request by %s', async (_what, text, labels) => {
      const user = userEvent.setup();
      render(RequestsPage);
      await settle();

      await user.click(chip('All'));
      await user.type(search(), text);

      expect(shownLabels()).toEqual(labels);
    });

    it('searches within the chosen filter', async () => {
      const user = userEvent.setup();
      render(RequestsPage);
      await settle();

      await user.click(chip('Closed'));
      await user.type(search(), 'robot');

      expect(screen.getByText('No request matches the search.')).toBeInTheDocument();
    });

    it('clears the search and the filter from the empty result', async () => {
      const user = userEvent.setup();
      render(RequestsPage);
      await settle();

      await user.click(chip('Ready for pickup'));
      await user.type(search(), 'nothing like this');
      expect(screen.getByRole('heading', { name: 'Nothing here' })).toBeInTheDocument();

      await user.click(screen.getByRole('button', { name: 'Clear search and filters' }));

      expect(search()).toHaveValue('');
      expect(chip('All')).toHaveAttribute('aria-pressed', 'true');
      expect(rowButtons()).toHaveLength(8);
    });

    it('ignores the spaces around the text', async () => {
      const user = userEvent.setup();
      render(RequestsPage);
      await settle();

      await user.type(search(), '  gear  ');

      expect(shownLabels()).toEqual(['PR-3']);
    });
  });
  describe('sorting', () => {
    const sortBy = () => screen.getByRole('combobox', { name: 'Sort by' });
    const direction = (label: string, dir: 'Ascending' | 'Descending') => screen.getByRole('button', { name: `${label}: ${dir}` });

    const showAll = async () => {
      const user = userEvent.setup();
      render(RequestsPage);
      await settle();
      await user.click(chip('All'));
      return user;
    };

    it('sorts by stage by default, what staff can act on first', async () => {
      await showAll();

      expect(sortBy()).toHaveTextContent('Stage');
      expect(direction('Stage', 'Ascending')).toHaveAttribute('aria-pressed', 'true');
      expect(direction('Stage', 'Descending')).toHaveAttribute('aria-pressed', 'false');
      expect(shownLabels()).toEqual(['PR-1', 'PR-2', 'PR-8', 'PR-3', 'PR-4', 'PR-7', 'PR-5', 'PR-6']);
    });

    it('follows every stage in order, and an unknown state last', async () => {
      const stages = ['canceled', 'rejected', 'mystery', 'completed', 'picked_up', 'ready', 'printing', 'approved', 'changes', 'submitted', 'unconfirmed'];
      api.requests.mockResolvedValue({
        requests: stages.map((s, i) => summary({ id: s, label: `PR-${i}`, status: s, created_at: `2026-11-${String(10 + i)}T00:00:00Z` })),
        statuses: [],
      });
      await showAll();

      expect(rowButtons().map((b) => b.textContent.trim().split(' ')[0])).toEqual(
        ['submitted', 'changes', 'approved', 'printing', 'ready', 'unconfirmed', 'picked_up', 'completed', 'rejected', 'canceled', 'mystery'].map(
          (s) => `PR-${stages.indexOf(s)}`,
        ),
      );
    });

    it('puts the oldest first within a stage, whichever the direction', async () => {
      const user = userEvent.setup();
      api.requests.mockResolvedValue({
        requests: [
          summary({ id: 'a', label: 'PR-10', status: 'submitted', created_at: '2026-11-03T00:00:00Z' }),
          summary({ id: 'b', label: 'PR-11', status: 'approved', created_at: '2026-11-01T00:00:00Z' }),
          summary({ id: 'c', label: 'PR-12', status: 'submitted', created_at: '2026-11-02T00:00:00Z' }),
        ],
        statuses: [],
      });
      render(RequestsPage);
      await settle();

      expect(shownLabels()).toEqual(['PR-12', 'PR-10', 'PR-11']);
      await user.click(direction('Stage', 'Descending'));
      expect(shownLabels()).toEqual(['PR-11', 'PR-12', 'PR-10']);
    });

    it('turns the stages round', async () => {
      const user = await showAll();

      await user.click(direction('Stage', 'Descending'));

      expect(direction('Stage', 'Descending')).toHaveAttribute('aria-pressed', 'true');
      expect(shownLabels()).toEqual(['PR-6', 'PR-5', 'PR-7', 'PR-4', 'PR-3', 'PR-8', 'PR-2', 'PR-1']);
    });

    it('sorts by when a request was sent, the newest first', async () => {
      const user = await showAll();

      await choose(user, 'Sort by', 'Submitted');

      expect(sortBy()).toHaveTextContent('Submitted');
      expect(direction('Submitted', 'Descending')).toHaveAttribute('aria-pressed', 'true');
      expect(shownLabels()).toEqual(['PR-8', 'PR-7', 'PR-3', 'PR-2', 'PR-1', 'PR-4', 'PR-6', 'PR-5']);

      await user.click(direction('Submitted', 'Ascending'));
      expect(shownLabels()).toEqual(['PR-5', 'PR-6', 'PR-4', 'PR-1', 'PR-2', 'PR-3', 'PR-7', 'PR-8']);
    });

    it('sorts by when a request is needed, those with no date last', async () => {
      const user = await showAll();

      await choose(user, 'Sort by', 'Needed by');

      expect(direction('Needed by', 'Ascending')).toHaveAttribute('aria-pressed', 'true');
      expect(shownLabels()).toEqual(['PR-3', 'PR-2', 'PR-5', 'PR-6', 'PR-4', 'PR-1', 'PR-7', 'PR-8']);
    });

    it('keeps the requests with no date last when the dates turn round', async () => {
      const user = await showAll();

      await choose(user, 'Sort by', 'Needed by');
      await user.click(direction('Needed by', 'Descending'));

      expect(shownLabels()).toEqual(['PR-2', 'PR-3', 'PR-5', 'PR-6', 'PR-4', 'PR-1', 'PR-7', 'PR-8']);
    });

    it('sorts within the chosen filter', async () => {
      const user = userEvent.setup();
      render(RequestsPage);
      await settle();

      await choose(user, 'Sort by', 'Needed by');

      expect(shownLabels()).toEqual(['PR-3', 'PR-2', 'PR-4', 'PR-1', 'PR-7', 'PR-8']);
    });
  });
});
