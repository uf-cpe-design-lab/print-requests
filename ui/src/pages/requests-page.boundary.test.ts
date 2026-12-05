import { render, screen } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { holdFakeApi } from '../test/fake-api';
import { failing } from '../test/throwing';
import ThrowingTab from '../test/throwing-tab.svelte';
import RequestsPage from './requests-page.svelte';

// The Form tab is swapped for one that fails while it draws.
vi.mock('./form-tab.svelte', () => ({ default: ThrowingTab }));

describe('RequestsPage error boundary', () => {
  beforeEach(() => {
    holdFakeApi();
    failing.now = true;
  });

  it('keeps the page when a tab fails, says why and offers to try again', async () => {
    const user = userEvent.setup();
    const logged = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    render(RequestsPage);

    await user.click(screen.getByRole('tab', { name: /^Form/ }));

    expect(await screen.findByText('This tab stopped working: the form could not be read')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Print requests' })).toBeInTheDocument();
    expect(logged).toHaveBeenCalledWith('[print-requests]', expect.objectContaining({ message: 'the form could not be read' }));

    failing.now = false;
    await user.click(screen.getByRole('button', { name: 'Try again' }));

    expect(await screen.findByText('The tab works again.')).toBeInTheDocument();
    expect(screen.queryByText(/This tab stopped working/)).toBeNull();
  });
});
