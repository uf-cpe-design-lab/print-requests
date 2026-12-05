import { render, screen, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { FormField, Value } from '../lib/types';
import { ANY, materials } from '../test/fixtures';
import { choose } from '../test/select';
import Question from './Question.svelte';

const field = (over: Partial<FormField>): FormField => ({ id: 'q', type: 'text', scope: 'request', label: 'Question', ...over });

function question(f: FormField, props: { value?: Value; error?: string } = {}) {
  const onchange = vi.fn();
  const result = render(Question, { field: f, value: props.value, error: props.error, materials: materials(), anyName: ANY, onchange });
  return { ...result, onchange, user: userEvent.setup() };
}

describe('Question: text inputs', () => {
  it('draws a text question with its label, placeholder, help and limit', async () => {
    const { user, onchange } = question(
      field({ id: 'title', label: 'Project title', placeholder: 'Camera mount', help: 'Left empty, the name of the first file is used.', max_length: 120 }),
    );
    const input = screen.getByLabelText('Project title');
    expect(input).toHaveAttribute('type', 'text');
    expect(input).toHaveAttribute('placeholder', 'Camera mount');
    expect(input).toHaveAttribute('maxlength', '120');
    expect(input).toHaveAccessibleDescription('Left empty, the name of the first file is used.');
    await user.type(input, 'Tripod');
    expect(onchange).toHaveBeenLastCalledWith('Tripod');
  });

  it('marks a required question with *', () => {
    question(field({ label: 'Course', required: true }));
    expect(screen.getByLabelText('Course *')).toBeInTheDocument();
  });

  it('shows the current answer', () => {
    question(field({ label: 'Course' }), { value: 'Team 7' });
    expect(screen.getByLabelText('Course')).toHaveValue('Team 7');
  });

  it('shows its error, marks the input invalid and describes it', () => {
    question(field({ label: 'Course', required: true }), { error: 'This needs an answer.' });
    const input = screen.getByLabelText('Course *');
    expect(screen.getByRole('alert')).toHaveTextContent('This needs an answer.');
    expect(input).toHaveAttribute('aria-invalid', 'true');
    expect(input).toHaveAccessibleDescription('This needs an answer.');
  });

  it('draws a number with its bounds and a decimal keyboard, reporting the text typed', async () => {
    const { user, onchange } = question(field({ id: 'copies', type: 'number', label: 'Copies', min: 1, max: 50, step: 1, max_length: 3 }), { value: '' });
    const input = screen.getByLabelText('Copies');
    expect(input).toHaveAttribute('type', 'number');
    expect(input).toHaveAttribute('min', '1');
    expect(input).toHaveAttribute('max', '50');
    expect(input).toHaveAttribute('step', '1');
    expect(input).toHaveAttribute('inputmode', 'decimal');
    expect(input).not.toHaveAttribute('maxlength');
    await user.type(input, '3');
    expect(onchange).toHaveBeenLastCalledWith('3');
  });

  it('shows a number answer kept as a number', () => {
    question(field({ type: 'number', label: 'Copies' }), { value: 2 });
    expect(screen.getByLabelText('Copies')).toHaveValue(2);
  });

  describe('dates', () => {
    afterEach(() => {
      vi.useRealTimers();
    });

    it('does not let "Needed by" go before today', () => {
      vi.useFakeTimers({ toFake: ['Date'] });
      vi.setSystemTime(new Date(2026, 11, 5, 12));
      question(field({ id: 'needed_by', type: 'date', label: 'Needed by' }));
      const input = screen.getByLabelText('Needed by');
      expect(input).toHaveAttribute('type', 'date');
      expect(input).toHaveAttribute('min', '2026-12-05');
    });

    it('lets another date question go anywhere', () => {
      question(field({ id: 'started', type: 'date', label: 'Started' }));
      expect(screen.getByLabelText('Started')).not.toHaveAttribute('min');
    });

    it('reports the date picked', async () => {
      const { user, onchange } = question(field({ id: 'needed_by', type: 'date', label: 'Needed by' }));
      await user.type(screen.getByLabelText('Needed by'), '2027-01-15');
      expect(onchange).toHaveBeenLastCalledWith('2027-01-15');
    });
  });

  it.each([
    ['email', 'email'],
    ['url', 'url'],
  ] as const)('draws an %s question as an input of type %s', (type, inputType) => {
    question(field({ type, label: 'Answer' }));
    expect(screen.getByLabelText('Answer')).toHaveAttribute('type', inputType);
  });

  it('reports a link typed', async () => {
    const { user, onchange } = question(field({ type: 'url', label: 'Link' }));
    await user.type(screen.getByLabelText('Link'), 'https://example.edu/model');
    expect(onchange).toHaveBeenLastCalledWith('https://example.edu/model');
  });
});

describe('Question: textarea', () => {
  it('draws a textarea with three rows and its limit', async () => {
    const { user, onchange } = question(field({ id: 'notes', type: 'textarea', label: 'Comments', max_length: 4000, placeholder: 'Anything else' }));
    const area = screen.getByLabelText('Comments');
    expect(area.tagName).toBe('TEXTAREA');
    expect(area).toHaveAttribute('rows', '3');
    expect(area).toHaveAttribute('maxlength', '4000');
    expect(area).toHaveAttribute('placeholder', 'Anything else');
    await user.type(area, 'Two lines{Enter}here');
    expect(onchange).toHaveBeenLastCalledWith('Two lines\nhere');
  });

  it('shows its error', () => {
    question(field({ type: 'textarea', label: 'Comments' }), { error: 'At most 4000 characters.' });
    expect(screen.getByRole('alert')).toHaveTextContent('At most 4000 characters.');
    expect(screen.getByLabelText('Comments')).toHaveAttribute('aria-invalid', 'true');
  });
});

describe('Question: select', () => {
  const layer = field({
    id: 'layer_height',
    type: 'select',
    scope: 'part',
    label: 'Layer height',
    options: [
      { value: '0.12', label: '0.12 mm (fine)' },
      { value: '0.15', label: '0.15 mm (standard)' },
    ],
  });

  it('shows the chosen option and reports another', async () => {
    const { user, onchange } = question(layer, { value: '0.15' });
    const trigger = screen.getByLabelText('Layer height');
    expect(trigger).toHaveRole('combobox');
    expect(trigger).toHaveTextContent('0.15 mm (standard)');
    await choose(user, trigger, '0.12 mm (fine)');
    expect(onchange).toHaveBeenCalledWith('0.12');
  });

  it('shows its placeholder, or "Choose…"', () => {
    const { unmount } = question({ ...layer, placeholder: 'Pick one' }, { value: '' });
    expect(screen.getByLabelText('Layer height')).toHaveTextContent('Pick one');
    unmount();
    question(layer, { value: '' });
    expect(screen.getByLabelText('Layer height')).toHaveTextContent('Choose…');
  });

  it('marks the trigger invalid with its error', () => {
    question({ ...layer, required: true }, { value: '', error: 'This needs an answer.' });
    const trigger = screen.getByLabelText('Layer height *');
    expect(trigger).toHaveAttribute('aria-invalid', 'true');
    expect(trigger).toHaveAccessibleDescription('This needs an answer.');
  });
});

describe('Question: checkbox', () => {
  const agree = field({ id: 'agree', type: 'checkbox', label: 'I will pick it up myself', help: 'Within a week.' });

  it('reports ticking and unticking', async () => {
    const { user, onchange, rerender } = question(agree, { value: false });
    const box = screen.getByRole('checkbox', { name: 'I will pick it up myself' });
    expect(box).not.toBeChecked();
    expect(screen.getByText('Within a week.')).toBeInTheDocument();
    await user.click(box);
    expect(onchange).toHaveBeenLastCalledWith(true);
    await rerender({ value: true });
    expect(box).toBeChecked();
    await user.click(screen.getByText('I will pick it up myself'));
    expect(onchange).toHaveBeenLastCalledWith(false);
  });

  it('shows a required checkbox’s error', () => {
    question({ ...agree, required: true }, { value: false, error: 'Tick this box to go on.' });
    expect(screen.getByRole('checkbox', { name: 'I will pick it up myself *' })).toHaveAttribute('aria-invalid', 'true');
    expect(screen.getByRole('alert')).toHaveTextContent('Tick this box to go on.');
  });
});

describe('Question: multiselect', () => {
  const finish = field({
    id: 'finish',
    type: 'multiselect',
    label: 'Finishing',
    help: 'Pick any.',
    options: [
      { value: 'sand', label: 'Sanding' },
      { value: 'paint', label: 'Painting' },
      { value: 'glue', label: 'Gluing' },
    ],
  });

  it('draws a group of boxes, ticked by the answer', () => {
    question(finish, { value: ['paint'] });
    const group = screen.getByRole('group', { name: 'Finishing' });
    expect(within(group).getAllByRole('checkbox')).toHaveLength(3);
    expect(screen.getByRole('checkbox', { name: 'Painting' })).toBeChecked();
    expect(screen.getByRole('checkbox', { name: 'Sanding' })).not.toBeChecked();
    expect(screen.getByText('Pick any.')).toBeInTheDocument();
  });

  it('adds and removes choices', async () => {
    const { user, onchange } = question(finish, { value: ['paint'] });
    await user.click(screen.getByRole('checkbox', { name: 'Gluing' }));
    expect(onchange).toHaveBeenLastCalledWith(['paint', 'glue']);
    await user.click(screen.getByRole('checkbox', { name: 'Painting' }));
    expect(onchange).toHaveBeenLastCalledWith([]);
  });

  it('starts from no choices when the answer is not a list', async () => {
    const { user, onchange } = question(finish, { value: '' });
    await user.click(screen.getByRole('checkbox', { name: 'Sanding' }));
    expect(onchange).toHaveBeenLastCalledWith(['sand']);
  });

  it('shows its error', () => {
    question({ ...finish, required: true }, { value: [], error: 'This needs an answer.' });
    expect(screen.getByRole('group', { name: 'Finishing *' })).toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent('This needs an answer.');
  });
});

describe('Question: material', () => {
  const material = field({ id: 'material', type: 'material', scope: 'part', label: 'Material', help: 'Your first choice, then backups.', backups: 1 });

  it('draws the picker in a group, with nothing chosen at first', () => {
    question(material, { value: [] });
    const group = screen.getByRole('group', { name: 'Material' });
    expect(within(group).getByText('Your first choice, then backups.')).toBeInTheDocument();
    expect(within(group).getByRole('button', { name: 'No preference' })).toHaveAttribute('aria-pressed', 'false');
    expect(within(group).getByText('Pick your first choice.')).toBeInTheDocument();
  });

  it('reports the materials picked', async () => {
    const { user, onchange } = question(material, { value: [] });
    await user.click(screen.getByRole('button', { name: 'Prusament PLA Prusa Orange, PLA' }));
    expect(onchange).toHaveBeenLastCalledWith(['Prusament PLA Prusa Orange']);
  });

  it('allows one first choice and `backups` more', () => {
    question(material, { value: ['Prusament PLA Prusa Orange', ANY] });
    expect(screen.getByText(/first choice and 1 backups/)).toBeInTheDocument();
  });

  it('allows a single material when there are no backups', () => {
    question({ ...material, backups: undefined }, { value: [ANY] });
    expect(screen.getByText('Remove the material to choose another.')).toBeInTheDocument();
  });

  it('shows its error', () => {
    question(material, { value: [], error: 'One first choice and at most 1 backups.' });
    expect(screen.getByRole('alert')).toHaveTextContent('One first choice and at most 1 backups.');
  });
});

describe('Question: ids', () => {
  it('gives the same question in two places different ids', () => {
    const f = field({ label: 'Copies' });
    render(Question, { field: f, value: '', idPrefix: 'all-', onchange: () => {} });
    render(Question, { field: f, value: '', idPrefix: 'p0-', onchange: () => {} });
    const [a, b] = screen.getAllByLabelText('Copies');
    expect(a!.id).toMatch(/^all-q-/);
    expect(b!.id).toMatch(/^p0-q-/);
  });
});
