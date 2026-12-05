import { render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';

import { html } from '../test/snippet';
import Shell from './Shell.svelte';

const shell = (props: Partial<{ serviceName: string; contact: string; current: string }> = {}) =>
  render(Shell, { serviceName: 'Example Makerspace', contact: 'prints@example.edu', current: 'form', children: html('<p>Page body</p>'), ...props });

describe('Shell', () => {
  it('names the service in the header, linking home', () => {
    shell();
    const home = within(screen.getByRole('banner')).getByRole('link', { name: 'Example Makerspace' });
    expect(home).toHaveAttribute('href', '/');
  });

  it('falls back to "Print requests" with no service name', () => {
    shell({ serviceName: '' });
    expect(within(screen.getByRole('banner')).getByRole('link', { name: 'Print requests' })).toBeInTheDocument();
  });

  it('shows the contact in the footer', () => {
    shell();
    const footer = screen.getByRole('contentinfo');
    expect(footer).toHaveTextContent('prints@example.edu');
    expect(footer).toHaveTextContent('Built on Prusa Connect by Prusa Research');
  });

  it('renders the page inside main', () => {
    shell();
    expect(within(screen.getByRole('main')).getByText('Page body')).toBeInTheDocument();
  });

  it.each([
    ['form', 'New request', '/'],
    ['my', 'My requests', '/my'],
  ])('marks %s as the current page', (current, name, href) => {
    shell({ current });
    const nav = screen.getByRole('navigation', { name: 'Portal' });
    const link = within(nav).getByRole('link', { name });
    expect(link).toHaveAttribute('href', href);
    expect(link).toHaveAttribute('aria-current', 'page');
    for (const other of within(nav).getAllByRole('link').filter((l) => l !== link)) {
      expect(other).not.toHaveAttribute('aria-current');
    }
  });

  it('marks no link on a tracking page', () => {
    shell({ current: 'track' });
    for (const link of within(screen.getByRole('navigation')).getAllByRole('link')) {
      expect(link).not.toHaveAttribute('aria-current');
    }
  });
});
