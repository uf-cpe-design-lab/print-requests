import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';

import { html } from '../test/snippet';
import LinkButton from './LinkButton.svelte';

describe('LinkButton', () => {
  it('is a link, not a button, to its href', () => {
    render(LinkButton, { href: '/r/secret', children: html('<span>Open the tracking page</span>') });
    const link = screen.getByRole('link', { name: 'Open the tracking page' });
    expect(link).toHaveAttribute('href', '/r/secret');
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('looks like the library’s Button in the variant asked for', () => {
    const { unmount } = render(LinkButton, { href: '/', children: html('<span>Default</span>') });
    const plain = screen.getByRole('link', { name: 'Default' });
    expect(plain).toHaveAttribute('data-slot', 'button');
    const plainClass = plain.className;
    unmount();
    render(LinkButton, { href: '/', variant: 'ghost', children: html('<span>Ghost</span>') });
    const ghost = screen.getByRole('link', { name: 'Ghost' });
    expect(ghost.className).not.toBe(plainClass);
  });
});
