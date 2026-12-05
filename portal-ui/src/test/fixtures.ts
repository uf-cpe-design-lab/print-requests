// Answers the portal's routes give, built the way internal/form and
// internal/portal build them. Each builder takes overrides.
import type { Config, FormField, FormSpec, Material, PublicView } from '../lib/types';

export const ANY = '*';

/** The built-in questions of a new install (form.Default in Go). */
export const builtinFields = (): FormField[] => [
  { id: 'title', type: 'text', scope: 'request', builtin: true, label: 'Project title', placeholder: 'Camera mount', help: 'Left empty, the name of the first file is used.', max_length: 120 },
  { id: 'group', type: 'text', scope: 'request', label: 'Team or project', placeholder: 'Robotics team', max_length: 100, board: true },
  { id: 'needed_by', type: 'date', scope: 'request', builtin: true, label: 'Needed by', help: 'Leave empty when there is no rush.' },
  { id: 'notes', type: 'textarea', scope: 'request', builtin: true, label: 'Comments', help: 'Anything staff should know about this request.', max_length: 4000 },
  { id: 'material', type: 'material', scope: 'part', builtin: true, label: 'Material', help: 'Your first choice, then backups staff may use when it runs out.', backups: 3, any: 'No preference' },
  {
    id: 'layer_height', type: 'select', scope: 'part', builtin: true, label: 'Layer height', default: '0.15',
    options: [
      { value: '0.12', label: '0.12 mm (fine)' },
      { value: '0.15', label: '0.15 mm (standard)' },
      { value: '0.20', label: '0.20 mm (draft)' },
    ],
  },
  {
    id: 'infill', type: 'select', scope: 'part', builtin: true, label: 'Infill', default: '15',
    options: [
      { value: '10', label: '10%' },
      { value: '15', label: '15%' },
      { value: '20', label: '20%' },
      { value: '40', label: '40%' },
      { value: '100', label: '100%' },
    ],
  },
  {
    id: 'supports', type: 'select', scope: 'part', builtin: true, label: 'Supports', default: 'none',
    options: [
      { value: 'none', label: 'No supports' },
      { value: 'everywhere', label: 'Everywhere' },
      { value: 'buildplate', label: 'Build plate only' },
    ],
  },
  { id: 'copies', type: 'number', scope: 'part', builtin: true, label: 'Copies', default: '1', min: 1, max: 50, step: 1, required: true },
  { id: 'description', type: 'textarea', scope: 'part', builtin: true, label: 'Description', placeholder: 'What it is, which side faces up, anything we should know', max_length: 1000 },
];

export const formSpec = (over: Partial<FormSpec> = {}): FormSpec => ({
  title: 'Request a 3D print',
  intro: 'Send us the models you want printed.\nWe check every request.',
  terms: 'Requests are usually resolved within 5 business days.',
  fields: builtinFields(),
  ...over,
});

/** The catalogue as /api/config answers it: no preference first, then materials. */
export const materials = (): Material[] => [
  { name: ANY, label: 'No preference', in_stock: true, note: 'Staff choose from what is in stock' },
  { name: 'Prusament PLA Prusa Orange', type: 'PLA', color: '#ff8800', in_stock: true, id: 'mat-orange', photo: true },
  { name: 'Prusament PLA Galaxy Black', type: 'PLA', color: '#1a1a1a', in_stock: true },
  { name: 'Prusament PETG Signal White', type: 'PETG', color: '#f4f4f4', in_stock: true },
  { name: 'Generic ASA Grey', label: 'ASA, grey', type: 'ASA', color: '#888888', in_stock: true },
  { name: 'Prusament PC Blend Natural', type: 'PC', in_stock: false },
];

export const config = (over: Partial<Config> = {}): Config => ({
  service_name: 'Example Makerspace',
  contact: 'prints@example.edu',
  form: formSpec(),
  materials: materials(),
  any_material: ANY,
  max_upload_mib: 50,
  max_files: 5,
  extensions: ['.stl', '.3mf', '.obj', '.step'],
  allowed_domains: null,
  mail: true,
  email: '',
  estimates: true,
  estimates_note: '',
  ...over,
});

export const publicView = (over: Partial<PublicView> = {}): PublicView => ({
  id: 'req-1',
  label: 'PR-0042',
  title: 'Camera mount',
  name: 'Alice Example',
  email: 'alice@example.edu',
  group: 'Team 7',
  status: 'approved',
  status_label: 'Approved',
  options: { materials: ['Prusament PLA Prusa Orange'] },
  answers: [{ id: 'group', label: 'Team or project', type: 'text', value: 'Team 7', text: 'Team 7' }],
  files: [
    {
      id: 'f1',
      name: 'mount.stl',
      size: 2048,
      added_at: '2026-11-30T10:00:00Z',
      color: '#ff8800ff',
      settings: {
        copies: 2,
        answers: [
          { id: 'material', label: 'Material', type: 'material', value: ['Prusament PLA Prusa Orange'], text: 'Prusament PLA Prusa Orange' },
          { id: 'copies', label: 'Copies', type: 'number', value: 2, text: '2' },
        ],
      },
      estimate: { state: 'done', seconds: 5400, grams: 42, at: '2026-11-30T10:05:00Z' },
    },
  ],
  parts: [],
  printed: 0,
  total: 0,
  timeline: [],
  can_cancel: false,
  camera: false,
  created_at: '2026-11-30T10:00:00Z',
  ...over,
});

/** A model file of a given size. The bytes are zeros past the first. */
export const modelFile = (name: string, size = 1024): File => {
  const file = new File(['x'], name, { type: 'model/stl' });
  Object.defineProperty(file, 'size', { value: size });
  return file;
};
