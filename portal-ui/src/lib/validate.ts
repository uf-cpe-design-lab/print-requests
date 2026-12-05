import type { FormField, Value } from './types';

// The checks of internal/form, run in the browser so a mistake shows next to
// its question. The server checks everything again and has the last word.

const empty = (value: Value | undefined): boolean =>
  value === undefined ||
  (typeof value === 'string' && value.trim() === '') ||
  value === false ||
  (Array.isArray(value) && value.length === 0);

export function check(field: FormField, value: Value | undefined): string | undefined {
  if (field.type === 'checkbox') {
    return field.required && value !== true ? 'Tick this box to go on.' : undefined;
  }
  if (empty(value)) {
    return field.required ? 'This needs an answer.' : undefined;
  }

  if (field.type === 'number') {
    const n = typeof value === 'number' ? value : Number(String(value).trim());
    if (!Number.isFinite(n)) return 'This is a number.';
    if (field.min !== undefined && n < field.min) return `At least ${field.min}.`;
    if (field.max !== undefined && n > field.max) return `At most ${field.max}.`;
    if (field.step !== undefined) {
      const steps = (n - (field.min ?? 0)) / field.step;
      if (Math.abs(steps - Math.round(steps)) > 1e-6) return `In steps of ${field.step}.`;
    }
    return undefined;
  }

  if (field.type === 'material') {
    const list = value as string[];
    if (list.length > (field.backups ?? 0) + 1) return `One first choice and at most ${field.backups ?? 0} backups.`;
    return undefined;
  }

  if (field.type === 'multiselect') return undefined;

  const text = String(value).trim();
  const limit = field.max_length || (field.type === 'textarea' ? 4000 : 300);
  if ([...text].length > limit) return `At most ${limit} characters.`;

  if (field.type === 'email' && !/^[^\s<>,;@]+@[^\s<>,;@]+$/.test(text)) return 'This is an e-mail address.';
  if (field.type === 'url' && !/^https?:\/\//.test(text)) return 'A link starting with https://';
  if (field.pattern) {
    try {
      if (!new RegExp(`^(?:${field.pattern})$`).test(text)) {
        return field.pattern_hint || 'This does not have the expected form.';
      }
    } catch {
      // a pattern only Go reads; the server checks it
    }
  }
  return undefined;
}

/** The first answer of a question, before the person changes it. */
export function initial(field: FormField): Value | undefined {
  switch (field.type) {
    case 'checkbox':
      return field.default === 'true';
    case 'multiselect':
      return field.default ? field.default.split('\n') : [];
    case 'material':
      return [];
    case 'number':
      return field.default ?? '';
    default:
      return field.default ?? '';
  }
}

/** Whether two answers say the same. */
export function same(a: Value | undefined, b: Value | undefined): boolean {
  if (Array.isArray(a) || Array.isArray(b)) {
    const x = Array.isArray(a) ? a : [];
    const y = Array.isArray(b) ? b : [];
    return x.length === y.length && x.every((v, i) => v === y[i]);
  }
  return String(a ?? '') === String(b ?? '');
}

/** An answer as one short line of text. */
/** What people read for a kept material name: its label, such as the form's name for no preference. */
export type MaterialLabel = (name: string) => string;

export function short(field: FormField, value: Value | undefined, labelOf: MaterialLabel = (name) => name): string {
  if (value === undefined || value === '' || (Array.isArray(value) && value.length === 0)) return '';
  if (field.type === 'select') return field.options?.find((o) => o.value === value)?.label ?? String(value);
  if (field.type === 'multiselect')
    return (value as string[]).map((v) => field.options?.find((o) => o.value === v)?.label ?? v).join(', ');
  if (field.type === 'material') {
    const list = (value as string[]).map(labelOf);
    return list.length > 1 ? `${list[0]} (+${list.length - 1})` : (list[0] ?? '');
  }
  if (field.type === 'checkbox') return value ? field.label : '';
  if (field.id === 'copies') return `×${value}`;
  return String(value);
}
