// The library's toast, replaced by mocks so a test reads what a page raised.
import { vi } from 'vitest';

export const toastSpy = Object.assign(vi.fn(), {
  success: vi.fn(),
  warning: vi.fn(),
  error: vi.fn(),
  info: vi.fn(),
  message: vi.fn(),
  dismiss: vi.fn(),
});

/** The primitives module with its toast swapped for toastSpy. */
export const withToastSpy = <T extends object>(primitives: T): T => ({ ...primitives, toast: toastSpy });

/** Clears every toast mock. */
export const resetToasts = (): void => {
  toastSpy.mockClear();
  for (const fn of [toastSpy.success, toastSpy.warning, toastSpy.error, toastSpy.info, toastSpy.message, toastSpy.dismiss]) fn.mockClear();
};
