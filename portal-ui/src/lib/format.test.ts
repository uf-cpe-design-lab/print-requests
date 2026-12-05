import { afterEach, describe, expect, it, vi } from 'vitest';

import { bytes, dateTime, duration, grams, partVariant, statusVariant, today } from './format';

describe('duration', () => {
  it('says a dash for no time', () => {
    expect(duration(undefined)).toBe('—');
    expect(duration(0)).toBe('—');
    expect(duration(-5)).toBe('—');
  });

  it('says at least one minute', () => {
    expect(duration(1)).toBe('1 min');
    expect(duration(20)).toBe('1 min');
    expect(duration(150)).toBe('3 min'); // 2.5 rounds up
    expect(duration(59 * 60)).toBe('59 min');
  });

  it('says hours and minutes under a day', () => {
    expect(duration(3600)).toBe('1 h');
    expect(duration(5400)).toBe('1 h 30 min');
    expect(duration(3599)).toBe('1 h'); // 59.98 min rounds to an hour
    expect(duration(23 * 3600 + 59 * 60)).toBe('23 h 59 min');
  });

  it('says days and hours from a day on', () => {
    expect(duration(24 * 3600)).toBe('1 d 0 h');
    expect(duration(50 * 3600 + 30 * 60)).toBe('2 d 2 h');
  });
});

describe('grams', () => {
  it('says a dash for no weight', () => {
    expect(grams(undefined)).toBe('—');
    expect(grams(0)).toBe('—');
    expect(grams(-1)).toBe('—');
  });

  it('says grams, rounded, and kilograms from 1000 g', () => {
    expect(grams(12.4)).toBe('12 g');
    expect(grams(999.4)).toBe('999 g');
    expect(grams(1000)).toBe('1.00 kg');
    expect(grams(1534)).toBe('1.53 kg');
  });
});

describe('bytes', () => {
  it('says B, KB or MB', () => {
    expect(bytes(0)).toBe('0 B');
    expect(bytes(1023)).toBe('1023 B');
    expect(bytes(1024)).toBe('1 KB');
    expect(bytes(1536)).toBe('2 KB');
    expect(bytes(1024 * 1024)).toBe('1.0 MB');
    expect(bytes(1.5 * 1024 * 1024)).toBe('1.5 MB');
    expect(bytes(300 * 1024 * 1024)).toBe('300.0 MB');
  });
});

describe('dateTime', () => {
  it('says nothing for a date it cannot read', () => {
    expect(dateTime('')).toBe('');
    expect(dateTime('not a date')).toBe('');
  });

  it('writes a date and time in the reader’s locale', () => {
    const iso = '2026-11-30T10:05:00Z';
    expect(dateTime(iso)).toBe(new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' }));
    expect(dateTime(iso)).toMatch(/2026/);
  });
});

describe('today', () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it('answers the local date as YYYY-MM-DD, padded', () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2026, 2, 4, 23, 30));
    expect(today()).toBe('2026-03-04');
    vi.setSystemTime(new Date(2026, 11, 31, 0, 5));
    expect(today()).toBe('2026-12-31');
  });
});

describe('statusVariant', () => {
  it.each([
    ['unconfirmed', 'warning'],
    ['changes', 'warning'],
    ['submitted', 'secondary'],
    ['approved', 'info'],
    ['printing', 'default'],
    ['ready', 'success'],
    ['completed', 'success'],
    ['rejected', 'destructive'],
    ['canceled', 'outline'],
    ['picked_up', 'outline'],
    ['something new', 'outline'],
  ])('%s is %s', (status, variant) => {
    expect(statusVariant(status)).toBe(variant);
  });
});

describe('partVariant', () => {
  it.each([
    ['printed', 'success'],
    ['printing', 'default'],
    ['scheduled', 'info'],
    ['checking', 'warning'],
    ['not printed', 'outline'],
    ['waiting', 'secondary'],
    ['', 'secondary'],
  ])('%s is %s', (status, variant) => {
    expect(partVariant(status)).toBe(variant);
  });
});
