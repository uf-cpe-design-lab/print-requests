import { render, screen, waitFor, within } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { FormAnswer, FormField, FormSpec } from '../lib/types';
import { holdFakeApi, type FakeApi } from '../test/fake-api';
import { field, formAnswer, formSpec, status } from '../test/fixtures';
import { resetToasts, toastSpy } from '../test/toast';
import { choose, closeSelect, dialogClosed, openSelect, optionLabels, settle } from '../test/ui';
import FormTab from './form-tab.svelte';

vi.mock('@prusa/connect-ui/primitives', async (importOriginal) =>
  (await import('../test/toast')).withToastSpy(await importOriginal<object>()),
);

const requestList = () => screen.getByText('Asked once per request').closest<HTMLElement>('[data-slot="card"]')!;
const partList = () => screen.getByText('Asked for every part').closest<HTMLElement>('[data-slot="card"]')!;
const labelsIn = (list: HTMLElement) =>
  [...list.querySelectorAll(':scope ul > li')].map((li) => li.querySelector('span.font-medium')?.textContent);
const save = () => screen.getByRole('button', { name: 'Save' });
const saved = (): FormSpec => {
  const calls = vi.mocked(api.setForm).mock.calls;
  return calls[calls.length - 1]![0];
};

let api: FakeApi;

describe('FormTab', () => {
  const show = async (answer: Partial<FormAnswer> = {}) => {
    api.form.mockResolvedValue(formAnswer(answer));
    const view = render(FormTab);
    await settle();
    return view;
  };

  beforeEach(() => {
    resetToasts();
    ({ api } = holdFakeApi());
    api.setForm.mockImplementation(async (spec) => ({ form: JSON.parse(JSON.stringify(spec)) as FormSpec }));
  });

  describe('loading and saving', () => {
    it('stands a skeleton while the form is read', () => {
      api.form.mockReturnValue(new Promise(() => undefined));
      render(FormTab);

      expect(screen.getByLabelText('Reading the form')).toBeInTheDocument();
    });

    it('says why the form cannot be read', async () => {
      api.form.mockRejectedValue(new Error('Form store is down.'));
      render(FormTab);

      expect(await screen.findByText('Form store is down.')).toBeInTheDocument();
      expect(screen.queryByLabelText('Reading the form')).toBeNull();
    });

    it('shows the page’s title, intro and terms', async () => {
      await show({ form: formSpec({ title: 'Request a print', intro: 'Send your models.', terms: 'Be nice.' }) });

      expect(screen.getByRole('textbox', { name: 'Title' })).toHaveValue('Request a print');
      expect(screen.getByRole('textbox', { name: 'Introduction' })).toHaveValue('Send your models.');
      expect(screen.getByRole('textbox', { name: 'Terms' })).toHaveValue('Be nice.');
      expect(screen.getByText('The portal shows this form.')).toBeInTheDocument();
      expect(save()).toBeDisabled();
      expect(screen.getByRole('button', { name: 'Discard' })).toBeDisabled();
    });

    it('saves a change and says the portal shows it', async () => {
      const user = userEvent.setup();
      await show();

      await user.clear(screen.getByRole('textbox', { name: 'Title' }));
      await user.type(screen.getByRole('textbox', { name: 'Title' }), 'Ask for a print');
      expect(screen.getByText('Unsaved changes')).toBeInTheDocument();
      await user.click(save());

      expect(saved().title).toBe('Ask for a print');
      expect(toastSpy.success).toHaveBeenCalledWith('The form is saved. The portal shows it now.');
      await waitFor(() => expect(screen.getByText('The portal shows this form.')).toBeInTheDocument());
      expect(save()).toBeDisabled();
    });

    it('keeps the changes and says why a save was refused', async () => {
      const user = userEvent.setup();
      await show();
      api.setForm.mockRejectedValue({ problem: { detail: 'Two questions share the key course.' } });

      await user.type(screen.getByRole('textbox', { name: 'Terms' }), 'x');
      await user.click(save());

      expect(await screen.findByText('Two questions share the key course.')).toBeInTheDocument();
      expect(screen.getByText('Unsaved changes')).toBeInTheDocument();
    });

    it('discards the changes', async () => {
      const user = userEvent.setup();
      await show();

      await user.type(screen.getByRole('textbox', { name: 'Introduction' }), ' More.');
      await user.click(screen.getByRole('button', { name: 'Discard' }));

      expect(screen.getByRole('textbox', { name: 'Introduction' })).toHaveValue('Send your models.');
      expect(screen.getByText('The portal shows this form.')).toBeInTheDocument();
    });

    it('says when estimates are off', async () => {
      await show({ estimates: false, estimates_note: 'The slicer is not installed.' });

      expect(screen.getByText('Estimates off')).toHaveAttribute('title', 'The slicer is not installed.');
    });

    it('opens the portal', async () => {
      const user = userEvent.setup();
      const open = vi.fn();
      vi.stubGlobal('open', open);
      await show();

      await user.click(screen.getByRole('button', { name: 'Open the portal' }));

      expect(open).toHaveBeenCalledWith('https://print.example.edu', '_blank', 'noopener');
    });

    it('finds the portal by its port without an address, and offers none without either', async () => {
      api.status.mockResolvedValueOnce(status({ portal_url: '', portal_port: 8090 }));
      const open = vi.fn();
      vi.stubGlobal('open', open);
      const user = userEvent.setup();
      const first = await show();
      await user.click(screen.getByRole('button', { name: 'Open the portal' }));
      expect(open).toHaveBeenCalledWith(`http://${location.hostname}:8090`, '_blank', 'noopener');
      first.unmount();

      api.status.mockResolvedValueOnce(status({ portal_url: '', portal_port: 0 }));
      await show();
      expect(screen.queryByRole('button', { name: 'Open the portal' })).toBeNull();
    });
  });

  describe('the questions', () => {
    it('lists the questions asked once per request and those asked for every part', async () => {
      await show();

      expect(within(requestList()).getByText('About the whole request, such as the team or project.')).toBeInTheDocument();
      expect(labelsIn(requestList())).toEqual(['Title', 'Course', 'Team']);
      expect(labelsIn(partList())).toEqual(['Layer height', 'Colour note']);
    });

    it('draws each question’s type, note and choices', async () => {
      await show({
        form: formSpec({
          fields: [
            field({ id: 'title', label: 'Title', builtin: true, required: true }),
            field({ id: 'course', label: 'Course', help: 'Which course is it for?', board: true }),
            field({ id: 'team', label: 'Team' }),
            field({
              id: 'size',
              type: 'select',
              label: 'Size',
              options: [
                { value: 's', label: 'Small' },
                { value: 'l', label: 'Large' },
              ],
            }),
          ],
        }),
      });

      const [title, course, team, size] = [...requestList().querySelectorAll<HTMLElement>(':scope ul > li')];
      expect(within(title!).getByLabelText('required')).toBeInTheDocument();
      expect(within(title!).getByText('built in')).toBeInTheDocument();
      expect(within(title!).getByText('Short text')).toBeInTheDocument();
      expect(within(title!).getByText('Names the request on the board and in e-mails.')).toBeInTheDocument();
      expect(within(course!).getByText('on the board')).toBeInTheDocument();
      expect(within(course!).getByText('Which course is it for?')).toBeInTheDocument();
      // A question with no help is described by its key.
      expect(within(team!).getByText('team')).toBeInTheDocument();
      expect(within(size!).getByText('Dropdown')).toBeInTheDocument();
      expect(size).toHaveTextContent('· Small, Large');
    });

    it('adds a question at the end of each list, with a key of its own', async () => {
      const user = userEvent.setup();
      await show();

      await user.click(within(requestList()).getByRole('button', { name: 'Add a question' }));
      await user.click(within(requestList()).getByRole('button', { name: 'Add a question' }));
      await user.click(within(partList()).getByRole('button', { name: 'Add a question' }));

      expect(labelsIn(requestList())).toEqual(['Title', 'Course', 'Team', 'New question', 'New question']);
      expect(labelsIn(partList())).toEqual(['Layer height', 'Colour note', 'New question']);
      // The newest question opens for editing.
      expect(screen.getByRole('textbox', { name: 'Key' })).toHaveValue('part_question');

      await user.click(save());
      const added = saved().fields.slice(-3).map((f) => [f.id, f.scope, f.type, f.label]);
      expect(added).toEqual([
        ['question', 'request', 'text', 'New question'],
        ['question_2', 'request', 'text', 'New question'],
        ['part_question', 'part', 'text', 'New question'],
      ]);
    });

    it('edits a question’s label, key, help and placeholder', async () => {
      const user = userEvent.setup();
      await show();

      await user.click(screen.getByRole('button', { name: 'Edit Team' }));
      const label = screen.getByRole('textbox', { name: 'Label' });
      await user.clear(label);
      await user.type(label, 'Project team');
      await user.clear(screen.getByRole('textbox', { name: 'Key' }));
      await user.type(screen.getByRole('textbox', { name: 'Key' }), 'project_team');
      await user.type(screen.getByRole('textbox', { name: 'Help text' }), 'Who works on it');
      await user.type(screen.getByRole('textbox', { name: 'Placeholder' }), 'Rocket club');
      await user.click(screen.getByRole('button', { name: 'Done' }));

      expect(screen.queryByRole('textbox', { name: 'Label' })).toBeNull();
      expect(labelsIn(requestList())).toEqual(['Title', 'Course', 'Project team']);
      await user.click(save());
      expect(saved().fields[2]).toMatchObject({ id: 'project_team', label: 'Project team', help: 'Who works on it', placeholder: 'Rocket club' });
    });

    it('limits and checks a text answer', async () => {
      const user = userEvent.setup();
      await show();

      await user.click(screen.getByRole('button', { name: 'Edit Course' }));
      await user.type(screen.getByRole('spinbutton', { name: 'Longest answer' }), '120');
      screen.getByRole('textbox', { name: 'Pattern' }).focus();
      await user.paste('[A-Z]{2}');
      await user.type(screen.getByRole('textbox', { name: 'Said when it does not match' }), 'Like ME');
      await user.click(save());

      expect(saved().fields[1]).toMatchObject({ max_length: 120, pattern: '[A-Z]{2}', pattern_hint: 'Like ME' });
    });

    it('opens and closes the editor with the pencil', async () => {
      const user = userEvent.setup();
      await show();

      await user.click(screen.getByRole('button', { name: 'Edit Course' }));
      expect(screen.getByRole('textbox', { name: 'Label' })).toHaveValue('Course');
      await user.click(screen.getByRole('button', { name: 'Edit Course' }));
      expect(screen.queryByRole('textbox', { name: 'Label' })).toBeNull();
    });

    it('lets a built-in question be renamed and left out, but not removed or rekeyed', async () => {
      const user = userEvent.setup();
      await show();

      expect(screen.queryByRole('button', { name: 'Remove Title' })).toBeNull();
      const asked = within(requestList().querySelector<HTMLElement>('ul > li')!).getByRole('switch');
      expect(asked).toHaveAttribute('aria-checked', 'true');
      await user.click(asked);
      expect(within(requestList().querySelector<HTMLElement>('ul > li')!).getByText('Left out')).toBeInTheDocument();

      await user.click(screen.getByRole('button', { name: 'Edit Title' }));
      expect(screen.queryByRole('textbox', { name: 'Key' })).toBeNull();
      expect(screen.queryByRole('combobox', { name: 'Question type' })).toBeNull();

      await user.click(save());
      expect(saved().fields[0]).toMatchObject({ id: 'title', off: true });
    });

    it('removes a question of its own', async () => {
      const user = userEvent.setup();
      await show();

      await user.click(screen.getByRole('button', { name: 'Edit Course' }));
      await user.click(screen.getByRole('button', { name: 'Remove Course' }));

      expect(labelsIn(requestList())).toEqual(['Title', 'Team']);
      expect(screen.queryByRole('textbox', { name: 'Label' })).toBeNull();
      await user.click(save());
      expect(saved().fields.map((f) => f.id)).toEqual(['title', 'team', 'layer_height', 'colour_note']);
    });

    it('moves questions up and down within their list', async () => {
      const user = userEvent.setup();
      await show();

      expect(screen.getByRole('button', { name: 'Move Title up' })).toBeDisabled();
      expect(screen.getByRole('button', { name: 'Move Team down' })).toBeDisabled();
      expect(screen.getByRole('button', { name: 'Move Layer height up' })).toBeDisabled();

      await user.click(screen.getByRole('button', { name: 'Move Team up' }));
      expect(labelsIn(requestList())).toEqual(['Title', 'Team', 'Course']);
      await user.click(screen.getByRole('button', { name: 'Move Title down' }));
      expect(labelsIn(requestList())).toEqual(['Team', 'Title', 'Course']);
      await user.click(screen.getByRole('button', { name: 'Move Colour note up' }));
      expect(labelsIn(partList())).toEqual(['Colour note', 'Layer height']);

      await user.click(save());
      expect(saved().fields.map((f) => f.id)).toEqual(['team', 'title', 'course', 'colour_note', 'layer_height']);
    });

    it('moves a question between a request and its parts', async () => {
      const user = userEvent.setup();
      await show();

      await user.click(screen.getByRole('button', { name: 'Edit Team' }));
      await choose(user, 'When the question is asked', 'For every part');

      expect(labelsIn(requestList())).toEqual(['Title', 'Course']);
      // It keeps its place in the form's order.
      expect(labelsIn(partList())).toEqual(['Team', 'Layer height', 'Colour note']);
      // Only a request's question can show on the board.
      expect(screen.queryByRole('switch', { name: 'Show on the board' })).toBeNull();
      await user.click(save());
      expect(saved().fields.find((f) => f.id === 'team')?.scope).toBe('part');
    });

    it('marks a question required and shown on the board', async () => {
      const user = userEvent.setup();
      await show();

      await user.click(screen.getByRole('button', { name: 'Edit Course' }));
      await user.click(screen.getByRole('switch', { name: 'Required' }));
      await user.click(screen.getByRole('switch', { name: 'Show on the board' }));

      const course = requestList().querySelectorAll<HTMLElement>(':scope ul > li')[1]!;
      expect(within(course).getByLabelText('required')).toBeInTheDocument();
      expect(within(course).getByText('on the board')).toBeInTheDocument();
      await user.click(save());
      expect(saved().fields[1]).toMatchObject({ required: true, board: true });
    });
  });

  describe('types', () => {
    const edit = async (user: ReturnType<typeof userEvent.setup>, fields: FormField[]) => {
      await show({ form: formSpec({ fields }) });
      await user.click(screen.getByRole('button', { name: `Edit ${fields[0]!.label}` }));
    };

    it('offers the types the server takes, by name', async () => {
      const user = userEvent.setup();
      await edit(user, [field()]);

      await openSelect(user, 'Question type');
      expect(optionLabels()).toEqual([
        'Short text',
        'Long text',
        'Number',
        'Dropdown',
        'Multiple choice',
        'Yes / no box',
        'Date',
        'E-mail address',
        'Link',
        'Materials',
      ]);
    });

    it('gives a new dropdown two choices to start from, and edits them', async () => {
      const user = userEvent.setup();
      await edit(user, [field({ default: 'x' })]);

      await choose(user, 'Question type', 'Dropdown');
      expect(screen.getByRole('textbox', { name: 'Choice 1 label' })).toHaveValue('Option 1');
      expect(screen.getByRole('textbox', { name: 'Choice 2 value' })).toHaveValue('option_2');

      await user.clear(screen.getByRole('textbox', { name: 'Choice 1 label' }));
      await user.type(screen.getByRole('textbox', { name: 'Choice 1 label' }), 'Small');
      await user.click(screen.getAllByRole('button', { name: 'Start here' })[1]!);
      expect(screen.getByRole('button', { name: 'Starts here' })).toBeInTheDocument();
      await user.click(screen.getByRole('button', { name: 'Add a choice' }));
      await user.type(screen.getByRole('textbox', { name: 'Choice 3 label' }), 'Large');
      await user.type(screen.getByRole('textbox', { name: 'Choice 3 value' }), 'large');
      await user.click(screen.getByRole('button', { name: 'Remove choice 2' }));
      await user.click(save());

      expect(saved().fields[0]).toMatchObject({
        type: 'select',
        default: 'option_2',
        options: [
          { value: 'option_1', label: 'Small' },
          { value: 'large', label: 'Large' },
        ],
      });
    });

    it('keeps at least one choice', async () => {
      const user = userEvent.setup();
      await edit(user, [field({ type: 'multiselect', label: 'Finish', options: [{ value: 'm', label: 'Matte' }] })]);

      expect(screen.getByRole('button', { name: 'Remove choice 1' })).toBeDisabled();
      // A multiple choice has no single starting choice.
      expect(screen.queryByRole('button', { name: 'Start here' })).toBeNull();
    });

    it('sets the bounds and start of a number, and drops them for another type', async () => {
      const user = userEvent.setup();
      await edit(user, [field({ type: 'number', label: 'Count' })]);

      await user.type(screen.getByRole('spinbutton', { name: 'Smallest' }), '1');
      await user.type(screen.getByRole('spinbutton', { name: 'Largest' }), '9');
      await user.type(screen.getByRole('spinbutton', { name: 'Step' }), '2');
      await user.type(screen.getByRole('spinbutton', { name: 'Starts at' }), '3');
      await user.click(save());
      expect(saved().fields[0]).toMatchObject({ min: 1, max: 9, step: 2, default: '3' });

      await choose(user, 'Question type', 'Short text');
      await user.click(save());
      expect(saved().fields[0]).not.toHaveProperty('min');
      expect(saved().fields[0]).not.toHaveProperty('max');
      expect(saved().fields[0]).not.toHaveProperty('step');
      expect(saved().fields[0]!.default).toBe('');
    });

    it('holds the copies to whole steps', async () => {
      const user = userEvent.setup();
      await edit(user, [field({ id: 'copies', type: 'number', label: 'Copies', builtin: true, scope: 'part' })]);

      expect(screen.getByRole('spinbutton', { name: 'Step' })).toBeDisabled();
      expect(screen.queryByRole('switch', { name: 'Required' })).toBeNull();
    });

    it('starts a yes / no box ticked', async () => {
      const user = userEvent.setup();
      await edit(user, [field({ type: 'checkbox', label: 'Rush' })]);

      await user.click(screen.getByRole('switch', { name: 'Ticked at first' }));
      await user.click(save());
      expect(saved().fields[0]!.default).toBe('true');
    });

    it('starts a date on a day', async () => {
      const user = userEvent.setup();
      const { container } = await show({ form: formSpec({ fields: [field({ type: 'date', label: 'Due' })] }) });
      await user.click(screen.getByRole('button', { name: 'Edit Due' }));

      const day = container.querySelector<HTMLInputElement>('input[type="date"]')!;
      await user.type(day, '2027-01-15');
      await user.click(save());
      expect(saved().fields[0]!.default).toBe('2027-01-15');
    });

    it('sets how many backup materials and the choice that leaves it to staff', async () => {
      const user = userEvent.setup();
      await edit(user, [field({ id: 'material', type: 'material', label: 'Material', builtin: true, scope: 'part', backups: 1 })]);

      expect(screen.getByRole('combobox', { name: 'How many backup materials' })).toHaveTextContent('Up to 1');
      await openSelect(user, 'How many backup materials');
      expect(optionLabels()).toEqual(['None, one material only', 'Up to 1', 'Up to 2', 'Up to 3']);
      await closeSelect(user);
      await choose(user, 'How many backup materials', 'Up to 3');
      await user.type(screen.getByRole('textbox', { name: 'The choice that leaves it to staff' }), 'Any colour');
      await user.click(save());

      expect(saved().fields[0]).toMatchObject({ backups: 3, any: 'Any colour' });
    });

    it('maps each supports choice to what the slicer does', async () => {
      const user = userEvent.setup();
      await edit(user, [
        field({
          id: 'supports',
          type: 'select',
          label: 'Supports',
          builtin: true,
          scope: 'part',
          options: [{ value: 'none', label: 'None' }],
        }),
      ]);

      expect(screen.queryByRole('textbox', { name: 'Choice 1 value' })).toBeNull();
      await openSelect(user, 'What the slicer does for choice 1');
      expect(optionLabels()).toEqual(['No supports', 'Supports everywhere', 'Supports from the build plate', 'Support blockers (see note)']);
      await closeSelect(user);
      await user.click(screen.getByRole('button', { name: 'Add a choice' }));
      await choose(user, 'What the slicer does for choice 2', 'Supports everywhere');
      await user.type(screen.getByRole('textbox', { name: 'Choice 2 label' }), 'Lots');
      await user.click(save());

      expect(saved().fields[0]!.options).toEqual([
        { value: 'none', label: 'None' },
        { value: 'everywhere', label: 'Lots' },
      ]);
    });

    it('hints what a layer height or infill value means', async () => {
      const user = userEvent.setup();
      await show();

      await user.click(screen.getByRole('button', { name: 'Edit Layer height' }));
      expect(screen.getByRole('textbox', { name: 'Choice 1 value' })).toHaveAttribute('placeholder', 'mm, such as 0.15');
      expect(screen.getByText(/^Each choice’s value is the layer height in mm the slicer uses\./)).toHaveTextContent('· Fine, Normal');
    });
  });

  describe('export, import and starting over', () => {
    const json = () => screen.getByRole('textbox', { name: 'The form as JSON' });

    it('exports the form as JSON', async () => {
      const user = userEvent.setup();
      await show();

      await user.click(screen.getByRole('button', { name: 'Export / import' }));

      expect(screen.getByRole('dialog', { name: 'Export or import the form' })).toBeInTheDocument();
      expect(JSON.parse((json() as HTMLTextAreaElement).value)).toEqual(formSpec());
    });

    it('copies the JSON', async () => {
      const user = userEvent.setup();
      await show();
      const writeText = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue();

      await user.click(screen.getByRole('button', { name: 'Export / import' }));
      await user.click(screen.getByRole('button', { name: 'Copy' }));

      expect(writeText).toHaveBeenCalledWith(JSON.stringify(formSpec(), null, 2));
      expect(toastSpy.success).toHaveBeenCalledWith('Copied');
    });

    it('says so when the browser will not copy', async () => {
      const user = userEvent.setup();
      await show();
      vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValue(new Error('denied'));

      await user.click(screen.getByRole('button', { name: 'Export / import' }));
      await user.click(screen.getByRole('button', { name: 'Copy' }));

      expect(await screen.findByText('The browser did not allow copying. Select the text and copy it.')).toBeInTheDocument();
    });

    it('imports a pasted form, to be saved', async () => {
      const user = userEvent.setup();
      await show();
      const pasted: FormSpec = { title: 'Imported form', fields: [field({ id: 'club', label: 'Club' })] };

      await user.click(screen.getByRole('button', { name: 'Export / import' }));
      await user.clear(json());
      json().focus();
      await user.paste(JSON.stringify(pasted));
      await user.click(screen.getByRole('button', { name: 'Import' }));

      await dialogClosed();
      expect(toastSpy).toHaveBeenCalledWith('Imported. Save to use it.');
      expect(screen.getByRole('textbox', { name: 'Title' })).toHaveValue('Imported form');
      expect(labelsIn(requestList())).toEqual(['Club']);
      expect(screen.getByText('Unsaved changes')).toBeInTheDocument();
      await user.click(save());
      expect(saved()).toEqual(pasted);
    });

    it.each([
      ['not JSON', '{ nope', /JSON/],
      ['no fields', '{"title": "T"}', /^It needs a title and a list of fields\.$/],
      ['no title', '{"fields": []}', /^It needs a title and a list of fields\.$/],
      ['null', 'null', /^It needs a title and a list of fields\.$/],
    ])('refuses an import with %s', async (_what, text, problem) => {
      const user = userEvent.setup();
      await show();

      await user.click(screen.getByRole('button', { name: 'Export / import' }));
      await user.clear(json());
      json().focus();
      await user.paste(text);
      await user.click(screen.getByRole('button', { name: 'Import' }));

      expect(within(screen.getByRole('dialog')).getByText(problem)).toBeInTheDocument();
      expect(screen.getByRole('textbox', { name: 'Title' })).toHaveValue('Request a print');
    });

    it('starts over with the default form, to be saved', async () => {
      const user = userEvent.setup();
      await show();

      await user.click(screen.getByRole('button', { name: 'Start over' }));
      const dialog = screen.getByRole('alertdialog');
      expect(within(dialog).getByText('Start over with the default form?')).toBeInTheDocument();
      await user.click(within(dialog).getByRole('button', { name: 'Start over' }));

      expect(screen.getByRole('textbox', { name: 'Title' })).toHaveValue('Default form');
      expect(labelsIn(requestList())).toEqual(['Title']);
      expect(labelsIn(partList())).toEqual([]);
      expect(screen.getByText('Unsaved changes')).toBeInTheDocument();
      expect(api.setForm).not.toHaveBeenCalled();
    });

    it('keeps the form when starting over is cancelled', async () => {
      const user = userEvent.setup();
      await show();

      await user.click(screen.getByRole('button', { name: 'Start over' }));
      await user.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Cancel' }));

      expect(labelsIn(requestList())).toEqual(['Title', 'Course', 'Team']);
      expect(screen.getByText('The portal shows this form.')).toBeInTheDocument();
    });
  });
});
