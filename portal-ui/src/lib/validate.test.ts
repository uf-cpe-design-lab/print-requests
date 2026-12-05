import { describe, expect, it } from 'vitest';

import type { FormField } from './types';
import { check, initial, same, short } from './validate';

const field = (over: Partial<FormField>): FormField => ({ id: 'q', type: 'text', scope: 'request', label: 'Question', ...over });

describe('check: required answers', () => {
  it('asks for an answer to a required question left empty', () => {
    for (const type of ['text', 'textarea', 'number', 'select', 'date', 'email', 'url'] as const) {
      expect(check(field({ type, required: true }), ''), type).toBe('This needs an answer.');
      expect(check(field({ type, required: true }), undefined), type).toBe('This needs an answer.');
    }
    expect(check(field({ type: 'multiselect', required: true }), [])).toBe('This needs an answer.');
    expect(check(field({ type: 'material', required: true, scope: 'part' }), [])).toBe('This needs an answer.');
  });

  it('lets an optional question stay empty', () => {
    for (const type of ['text', 'textarea', 'number', 'select', 'date', 'email', 'url'] as const) {
      expect(check(field({ type }), ''), type).toBeUndefined();
    }
    expect(check(field({ type: 'multiselect' }), [])).toBeUndefined();
    expect(check(field({ type: 'material' }), [])).toBeUndefined();
  });

  it('wants a required checkbox ticked', () => {
    const box = field({ type: 'checkbox', required: true, label: 'I agree' });
    expect(check(box, false)).toBe('Tick this box to go on.');
    expect(check(box, undefined)).toBe('Tick this box to go on.');
    expect(check(box, 'true')).toBe('Tick this box to go on.');
    expect(check(box, true)).toBeUndefined();
    expect(check(field({ type: 'checkbox' }), false)).toBeUndefined();
  });

  it('counts an answer of only spaces as empty, as the server does', () => {
    expect(check(field({ required: true }), '   ')).toBe('This needs an answer.');
    expect(check(field({ type: 'number', required: true }), ' ')).toBe('This needs an answer.');
    // An optional number of spaces is no answer, not the number 0 below min.
    expect(check(field({ type: 'number', min: 1 }), ' ')).toBeUndefined();
  });
});

describe('check: numbers', () => {
  const copies = field({ id: 'copies', type: 'number', scope: 'part', min: 1, max: 50, step: 1, required: true });

  it('wants a number', () => {
    expect(check(copies, 'two')).toBe('This is a number.');
    expect(check(copies, 'Infinity')).toBe('This is a number.');
  });

  it('takes numbers as text or as numbers, trimmed', () => {
    expect(check(copies, '3')).toBeUndefined();
    expect(check(copies, ' 3 ')).toBeUndefined();
    expect(check(copies, 3)).toBeUndefined();
  });

  it('keeps to min and max', () => {
    expect(check(copies, '0')).toBe('At least 1.');
    expect(check(copies, '51')).toBe('At most 50.');
    expect(check(copies, '1')).toBeUndefined();
    expect(check(copies, '50')).toBeUndefined();
  });

  it('keeps to the step, counted from min', () => {
    expect(check(copies, '2.5')).toBe('In steps of 1.');
    const half = field({ type: 'number', min: 0.25, step: 0.5 });
    expect(check(half, '0.75')).toBeUndefined();
    expect(check(half, '1')).toBe('In steps of 0.5.');
    const tenths = field({ type: 'number', step: 0.1 });
    expect(check(tenths, '0.3')).toBeUndefined(); // no float error
  });

  it('has no bounds when none are set', () => {
    expect(check(field({ type: 'number' }), '-1000.123')).toBeUndefined();
  });
});

describe('check: materials', () => {
  it('takes a first choice and up to `backups` more', () => {
    const material = field({ id: 'material', type: 'material', scope: 'part', backups: 2 });
    expect(check(material, ['a'])).toBeUndefined();
    expect(check(material, ['a', 'b', 'c'])).toBeUndefined();
    expect(check(material, ['a', 'b', 'c', 'd'])).toBe('One first choice and at most 2 backups.');
  });

  it('takes only one when backups are not set', () => {
    const material = field({ id: 'material', type: 'material', scope: 'part' });
    expect(check(material, ['a', 'b'])).toBe('One first choice and at most 0 backups.');
  });
});

describe('check: text', () => {
  it('takes any choices of a multiselect', () => {
    expect(check(field({ type: 'multiselect', max_length: 1 }), ['long value', 'another'])).toBeUndefined();
  });

  it('limits text to 300 characters, a textarea to 4000, or max_length', () => {
    expect(check(field({}), 'a'.repeat(300))).toBeUndefined();
    expect(check(field({}), 'a'.repeat(301))).toBe('At most 300 characters.');
    expect(check(field({ type: 'textarea' }), 'a'.repeat(4000))).toBeUndefined();
    expect(check(field({ type: 'textarea' }), 'a'.repeat(4001))).toBe('At most 4000 characters.');
    expect(check(field({ max_length: 5 }), 'abcdef')).toBe('At most 5 characters.');
    expect(check(field({ type: 'select', max_length: 2 }), 'abc')).toBe('At most 2 characters.');
  });

  it('counts characters, not UTF-16 units, and trims first', () => {
    expect(check(field({ max_length: 3 }), '😀😀😀')).toBeUndefined();
    expect(check(field({ max_length: 3 }), '  abc  ')).toBeUndefined();
  });

  it('wants an e-mail address to look like one', () => {
    const email = field({ type: 'email' });
    expect(check(email, 'alice@example.edu')).toBeUndefined();
    expect(check(email, ' alice@example.edu ')).toBeUndefined();
    expect(check(email, 'alice')).toBe('This is an e-mail address.');
    expect(check(email, 'alice@')).toBe('This is an e-mail address.');
    expect(check(email, 'alice example@example.edu')).toBe('This is an e-mail address.');
    expect(check(email, 'a@b@example.edu')).toBe('This is an e-mail address.');
    expect(check(email, 'alice@example.edu, bob@example.edu')).toBe('This is an e-mail address.');
  });

  it('wants a link to start with http(s)://', () => {
    const url = field({ type: 'url' });
    expect(check(url, 'https://example.edu/model')).toBeUndefined();
    expect(check(url, 'http://example.edu')).toBeUndefined();
    expect(check(url, 'example.edu')).toBe('A link starting with https://');
    expect(check(url, 'ftp://example.edu')).toBe('A link starting with https://');
  });

  it('matches a pattern against the whole answer, saying its hint', () => {
    const code = field({ pattern: '[A-Z]{3} \\d{4}', pattern_hint: 'Like ABC 1234.' });
    expect(check(code, 'ABC 1234')).toBeUndefined();
    expect(check(code, 'ABC 12345')).toBe('Like ABC 1234.');
    expect(check(code, 'xABC 1234')).toBe('Like ABC 1234.');
    const either = field({ pattern: 'red|blue' });
    expect(check(either, 'red')).toBeUndefined();
    expect(check(either, 'redblue')).toBe('This does not have the expected form.');
  });

  it('leaves a pattern only Go reads to the server', () => {
    expect(check(field({ pattern: '(?i)abc' }), 'anything')).toBeUndefined();
  });

  it('checks a pattern on a date or select too', () => {
    expect(check(field({ type: 'select', pattern: 'a' }), 'b')).toBe('This does not have the expected form.');
  });
});

describe('initial', () => {
  it('starts a checkbox from its default', () => {
    expect(initial(field({ type: 'checkbox', default: 'true' }))).toBe(true);
    expect(initial(field({ type: 'checkbox' }))).toBe(false);
    expect(initial(field({ type: 'checkbox', default: 'yes' }))).toBe(false);
  });

  it('splits a multiselect default by line', () => {
    expect(initial(field({ type: 'multiselect', default: 'a\nb' }))).toEqual(['a', 'b']);
    expect(initial(field({ type: 'multiselect' }))).toEqual([]);
  });

  it('starts a material with nothing chosen', () => {
    expect(initial(field({ type: 'material', default: 'PLA' }))).toEqual([]);
  });

  it('starts other questions from their default or empty', () => {
    expect(initial(field({ type: 'number', default: '1' }))).toBe('1');
    expect(initial(field({ type: 'number' }))).toBe('');
    expect(initial(field({ type: 'select', default: '0.15' }))).toBe('0.15');
    expect(initial(field({ type: 'text' }))).toBe('');
  });
});

describe('same', () => {
  it('compares lists item by item, in order', () => {
    expect(same(['a', 'b'], ['a', 'b'])).toBe(true);
    expect(same(['a', 'b'], ['b', 'a'])).toBe(false);
    expect(same(['a'], ['a', 'b'])).toBe(false);
    expect(same([], undefined)).toBe(true);
    expect(same(undefined, ['a'])).toBe(false);
  });

  it('compares other answers as text', () => {
    expect(same('1', 1)).toBe(true);
    expect(same('', undefined)).toBe(true);
    expect(same(true, 'true')).toBe(true);
    expect(same('0.15', '0.20')).toBe(false);
  });
});

describe('short', () => {
  const layer = field({ id: 'layer_height', type: 'select', options: [{ value: '0.15', label: '0.15 mm (standard)' }] });

  it('says nothing for an empty answer', () => {
    expect(short(layer, undefined)).toBe('');
    expect(short(layer, '')).toBe('');
    expect(short(field({ type: 'multiselect' }), [])).toBe('');
  });

  it('says the label of a choice, or the value it does not know', () => {
    expect(short(layer, '0.15')).toBe('0.15 mm (standard)');
    expect(short(layer, '0.30')).toBe('0.30');
  });

  it('joins the labels of a multiselect', () => {
    const extras = field({ type: 'multiselect', options: [{ value: 'a', label: 'Sanding' }, { value: 'b', label: 'Painting' }] });
    expect(short(extras, ['a', 'b', 'c'])).toBe('Sanding, Painting, c');
  });

  it('says the first material and how many backups follow', () => {
    const material = field({ id: 'material', type: 'material' });
    const labelOf = (name: string) => (name === '*' ? 'No preference' : name);
    expect(short(material, ['*'], labelOf)).toBe('No preference');
    expect(short(material, ['PLA Orange', 'PLA Black', 'PETG'])).toBe('PLA Orange (+2)');
  });

  it('says the label of a ticked checkbox and nothing for an unticked one', () => {
    const box = field({ type: 'checkbox', label: 'Sand the supports' });
    expect(short(box, true)).toBe('Sand the supports');
    expect(short(box, false)).toBe('');
  });

  it('writes copies as ×n', () => {
    expect(short(field({ id: 'copies', type: 'number' }), '3')).toBe('×3');
    expect(short(field({ id: 'infill', type: 'number' }), 3)).toBe('3');
  });
});
