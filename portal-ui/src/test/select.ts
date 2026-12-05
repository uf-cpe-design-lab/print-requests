// Picking from the library's Select (bits-ui) under jsdom. Floating UI
// cannot measure there, so the open list stays `visibility: hidden`: its
// options are found with hidden: true and by their text, since a hidden
// node has no accessible name.
import { screen, within } from '@testing-library/svelte';
import type { UserEvent } from '@testing-library/user-event';

export async function options(): Promise<HTMLElement[]> {
  return screen.findAllByRole('option', { hidden: true });
}

export async function choose(user: UserEvent, trigger: HTMLElement, label: string) {
  await user.click(trigger);
  const listbox = await screen.findByRole('listbox', { hidden: true });
  const option = within(listbox)
    .getAllByRole('option', { hidden: true })
    .find((o) => o.textContent?.trim() === label);
  if (!option) throw new Error(`no option "${label}"`);
  await user.click(option);
}
