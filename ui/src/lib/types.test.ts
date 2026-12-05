import { describe, expect, it } from 'vitest';

import {
  ANY_MATERIAL,
  DECISION_LABEL,
  STATUS_LABEL,
  SUPPORTS_LABEL,
  decisionLabel,
  formatDuration,
  formatSize,
  formatWhen,
  materialLabel,
  partLabel,
  printerFit,
  settingsLine,
  sizeLine,
  stalePart,
  statusTone,
} from './types';

describe('ANY_MATERIAL and materialLabel', () => {
  it('keeps "no preference" as the * key', () => {
    expect(ANY_MATERIAL).toBe('*');
  });

  it('reads the * key as No preference', () => {
    expect(materialLabel(ANY_MATERIAL)).toBe('No preference');
  });

  it('reads a kept name as itself', () => {
    expect(materialLabel('PLA Orange')).toBe('PLA Orange');
  });

  it('prefers the label the Materials extension gives', () => {
    expect(materialLabel('pla-orange', { name: 'pla-orange', label: 'Prusament PLA Orange', in_stock: true })).toBe(
      'Prusament PLA Orange',
    );
    expect(materialLabel('*', { name: '*', label: 'Anything', in_stock: true })).toBe('Anything');
  });

  it('falls back to the name when the label is empty', () => {
    expect(materialLabel('PETG Blue', { name: 'PETG Blue', label: '', in_stock: true })).toBe('PETG Blue');
  });
});

describe('STATUS_LABEL', () => {
  it('names every request status', () => {
    expect(STATUS_LABEL).toEqual({
      unconfirmed: 'Awaiting e-mail',
      submitted: 'New',
      changes: 'Changes asked',
      approved: 'Approved',
      printing: 'Printing',
      ready: 'Ready for pickup',
      picked_up: 'Picked up',
      completed: 'Completed',
      rejected: 'Rejected',
      canceled: 'Canceled',
    });
  });
});

describe('decisionLabel', () => {
  it('names each decision', () => {
    expect(DECISION_LABEL).toEqual({
      submitted: 'Back to new',
      approved: 'Approve',
      changes: 'Ask for changes',
      rejected: 'Reject',
      canceled: 'Cancel',
      ready: 'Mark ready',
      picked_up: 'Picked up',
    });
    for (const [next, label] of Object.entries(DECISION_LABEL)) {
      expect(decisionLabel(next, 'submitted')).toBe(label);
    }
  });

  it.each(['ready', 'picked_up', 'completed'])('reads approving a %s request as reopening it', (from) => {
    expect(decisionLabel('approved', from)).toBe('Reopen to reprint');
  });

  it.each(['submitted', 'changes', 'printing', 'approved'])('reads approving a %s request as Approve', (from) => {
    expect(decisionLabel('approved', from)).toBe('Approve');
  });

  it('leaves the other decisions alone from a finished request', () => {
    expect(decisionLabel('picked_up', 'ready')).toBe('Picked up');
    expect(decisionLabel('canceled', 'completed')).toBe('Cancel');
  });

  it('reads sending an unconfirmed request on as confirming it for the requester', () => {
    expect(decisionLabel('submitted', 'unconfirmed')).toBe('Confirm for them');
    expect(decisionLabel('submitted', 'changes')).toBe('Back to new');
    expect(decisionLabel('submitted', 'approved')).toBe('Back to new');
    expect(decisionLabel('canceled', 'unconfirmed')).toBe('Cancel');
  });

  it('draws an unknown decision as its key', () => {
    expect(decisionLabel('archived', 'ready')).toBe('archived');
  });
});

describe('statusTone', () => {
  it.each([
    ['ready', 'success'],
    ['completed', 'success'],
    ['changes', 'warning'],
    ['unconfirmed', 'warning'],
    ['rejected', 'destructive'],
    ['picked_up', 'secondary'],
    ['canceled', 'secondary'],
    ['printing', 'info'],
    ['approved', 'info'],
    ['submitted', 'default'],
    ['something-new', 'default'],
  ] as const)('tones %s as %s', (status, tone) => {
    expect(statusTone(status)).toBe(tone);
  });
});

describe('formatDuration', () => {
  it('draws a dash for no time', () => {
    expect(formatDuration()).toBe('—');
    expect(formatDuration(0)).toBe('—');
  });

  it('draws minutes, at least one', () => {
    expect(formatDuration(20)).toBe('1 m');
    expect(formatDuration(59)).toBe('1 m');
    expect(formatDuration(300)).toBe('5 m');
    expect(formatDuration(3599)).toBe('59 m');
  });

  it('draws hours with two-digit minutes', () => {
    expect(formatDuration(3600)).toBe('1 h 00 m');
    expect(formatDuration(5400)).toBe('1 h 30 m');
    expect(formatDuration(3600 * 12 + 65)).toBe('12 h 01 m');
  });
});

describe('formatWhen', () => {
  it('draws nothing for no time', () => {
    expect(formatWhen()).toBe('');
    expect(formatWhen('')).toBe('');
  });

  it('draws the month, day and time in the reader’s locale', () => {
    const iso = '2026-03-14T15:09:00Z';
    const text = formatWhen(iso);

    expect(text).toBe(
      new Date(iso).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' }),
    );
    expect(text).toMatch(/14|15/);
    expect(text).not.toContain('2026');
  });
});

describe('formatSize', () => {
  it('draws kilobytes below a megabyte, at least one', () => {
    expect(formatSize(0)).toBe('1 KB');
    expect(formatSize(100)).toBe('1 KB');
    expect(formatSize(1536)).toBe('2 KB');
    expect(formatSize(500 * 1024)).toBe('500 KB');
    expect(formatSize((1 << 20) - 1)).toBe('1024 KB');
  });

  it('draws megabytes with one decimal', () => {
    expect(formatSize(1 << 20)).toBe('1.0 MB');
    expect(formatSize(1.5 * (1 << 20))).toBe('1.5 MB');
    expect(formatSize(42.26 * (1 << 20))).toBe('42.3 MB');
  });
});

describe('settingsLine', () => {
  it('is empty without settings', () => {
    expect(settingsLine()).toBe('');
    expect(settingsLine({ copies: 1 })).toBe('');
  });

  it('joins the layer height, infill, supports and copies', () => {
    expect(settingsLine({ layer_height: '0.2', infill: '15', supports: 'buildplate', copies: 3 })).toBe(
      '0.2 mm · 15% infill · Supports from the build plate · ×3',
    );
  });

  it('leaves one copy out', () => {
    expect(settingsLine({ layer_height: '0.15', copies: 1 })).toBe('0.15 mm');
  });

  it('names every supports choice and passes an unknown one through', () => {
    expect(SUPPORTS_LABEL).toEqual({
      none: 'No supports',
      everywhere: 'Supports everywhere',
      buildplate: 'Supports from the build plate',
      blockers: 'Support blockers (see note)',
    });
    expect(settingsLine({ supports: 'none', copies: 1 })).toBe('No supports');
    expect(settingsLine({ supports: 'organic', copies: 1 })).toBe('organic');
  });
});

describe('partLabel', () => {
  it('names the first copy by the file alone', () => {
    expect(partLabel({ name: 'gear.stl', copy: 1 })).toBe('gear.stl');
  });

  it('numbers the later copies', () => {
    expect(partLabel({ name: 'gear.stl', copy: 3 })).toBe('gear.stl #3');
  });
});

describe('sizeLine', () => {
  it('rounds each side to a millimetre', () => {
    expect(sizeLine({ x: 120.4, y: 79.6, z: 40 })).toBe('120 × 80 × 40 mm');
  });
});

describe('printerFit', () => {
  it.each([
    ['MK4S', 'MK4S'],
    ['COREONE', 'CoreOne'],
    ['XL5', 'XL'],
    ['XLIS', 'XL'],
    ['XL5IS', 'XL'],
    ['MINIIS', 'MINI'],
    ['MK3.9', 'MK3.9'],
    ['mk4s', 'MK4S'],
  ])('fits G-code for %s on a %s', (sliced, printer) => {
    expect(printerFit(sliced, printer)).toBe('match');
  });

  it.each([
    ['MK4', 'MK4S'],
    ['MK4S', 'MK4'],
    ['XL', 'MK4S'],
    ['COREONE', 'XL'],
    ['MINI', 'MINIS'],
  ])('does not fit G-code for %s on a %s', (sliced, printer) => {
    expect(printerFit(sliced, printer)).toBe('other');
  });

  it('cannot tell without both models', () => {
    expect(printerFit(undefined, 'MK4S')).toBe('unknown');
    expect(printerFit('MK4S', undefined)).toBe('unknown');
    expect(printerFit('', '')).toBe('unknown');
    expect(printerFit('--', 'MK4S')).toBe('unknown');
  });
});

describe('stalePart', () => {
  const part = (status: string, request_status?: string) => ({ status, request_status });

  it.each(['draft', 'prepared', 'sending', 'printing'])('warns on a %s bed', (bedStatus) => {
    expect(stalePart(part('planned', 'ready'), bedStatus)).toBe('Its request is already ready for pickup.');
  });

  it.each(['finished', 'reviewed', 'archived'])('says nothing on a %s bed', (bedStatus) => {
    expect(stalePart(part('printed', 'completed'), bedStatus)).toBe('');
  });

  it.each([
    ['ready', 'Its request is already ready for pickup.'],
    ['picked_up', 'Its request was already picked up.'],
    ['completed', 'Its request is already completed.'],
    ['rejected', 'Its request was not accepted.'],
    ['canceled', 'Its request was canceled.'],
  ])('says why a part of a %s request may not need printing', (requestStatus, text) => {
    expect(stalePart(part('planned', requestStatus), 'draft')).toBe(text);
  });

  it('puts the request’s state before the part’s', () => {
    expect(stalePart(part('printed', 'canceled'), 'draft')).toBe('Its request was canceled.');
  });

  it('says so for a part already printed or dropped', () => {
    expect(stalePart(part('printed', 'approved'), 'prepared')).toBe('This part is already printed.');
    expect(stalePart(part('dropped', 'printing'), 'printing')).toBe('This part was dropped from its request.');
  });

  it('says nothing for a part that needs printing', () => {
    expect(stalePart(part('planned', 'approved'), 'draft')).toBe('');
    expect(stalePart(part('printing'), 'printing')).toBe('');
  });
});
