// Steps a person takes through the library's controls, shared by the tests.
import { screen, waitFor } from '@testing-library/svelte';
import type { UserEvent } from '@testing-library/user-event';
import { expect } from 'vitest';

/** The open list of a Select, if one is open. */
export const selectSurface = (): HTMLElement | null =>
  document.querySelector<HTMLElement>('[data-slot="select-content"]');

/** The option of the open Select with this label. */
export const selectOption = (label: string): HTMLElement | null =>
  document.querySelector<HTMLElement>(`[data-slot="select-item"][data-label="${CSS.escape(label)}"]`) ??
  // An item given no label of its own is found by its text.
  [...document.querySelectorAll<HTMLElement>('[data-slot="select-item"]')].find((o) => o.textContent.trim() === label) ??
  null;

/** Opens the Select named `name` from the keyboard. */
export const openSelect = async (user: UserEvent, name: string): Promise<void> => {
  screen.getByRole('combobox', { name }).focus();
  await user.keyboard('{Enter}');
  await waitFor(() => expect(selectSurface()).not.toBeNull());
};

/** Opens the Select named `name` and picks the option labelled `label`. */
export const choose = async (user: UserEvent, name: string, label: string): Promise<void> => {
  await openSelect(user, name);
  const option = selectOption(label);
  if (option === null) throw new Error(`no option ${label} in ${name}`);
  await user.click(option);
  await waitFor(() => expect(selectSurface()).toBeNull());
};

/** The labels of the open Select's options, in order. */
export const optionLabels = (): string[] =>
  [...document.querySelectorAll<HTMLElement>('[data-slot="select-item"]')].map((o) => o.dataset.label ?? '');

/** Waits for the promises a page started on mount to settle. */
export const settle = async (): Promise<void> => {
  for (let i = 0; i < 5; i++) await new Promise((resolve) => setTimeout(resolve, 0));
};

/** The material pills inside an element, as "2. PLA Orange" or "PLA Orange". */
export const pillTexts = (within: Element): string[] =>
  [...within.querySelectorAll('[data-slot="material-pill"]')].map((pill) => {
    const order = pill.querySelector('[data-slot="material-pill-order"]')?.textContent.trim();
    const label = pill.querySelector('[data-slot="material-pill-label"]')?.textContent.trim() ?? '';
    return order ? `${order}. ${label}` : label;
  });

/** Closes the open Select with Escape and waits for its list to go. */
export const closeSelect = async (user: UserEvent): Promise<void> => {
  await user.keyboard('{Escape}');
  await waitFor(() => expect(selectSurface()).toBeNull());
};

/** Waits for a dialog to close and give the page back its pointer. */
export const dialogClosed = async (): Promise<void> => {
  await waitFor(() => {
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(document.body.style.pointerEvents).not.toBe('none');
  });
};
