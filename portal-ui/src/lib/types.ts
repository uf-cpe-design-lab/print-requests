// The JSON the portal's Go handlers answer. The Go structs in internal/form,
// internal/app and internal/store are the contract; these mirror them.

export type FieldType =
  | 'text'
  | 'textarea'
  | 'number'
  | 'select'
  | 'multiselect'
  | 'checkbox'
  | 'date'
  | 'email'
  | 'url'
  | 'material';

export interface Option {
  value: string;
  label: string;
}

export interface FormField {
  id: string;
  type: FieldType;
  scope: 'request' | 'part';
  builtin?: boolean;
  off?: boolean;
  label: string;
  help?: string;
  placeholder?: string;
  required?: boolean;
  options?: Option[];
  default?: string;
  min?: number;
  max?: number;
  step?: number;
  max_length?: number;
  pattern?: string;
  pattern_hint?: string;
  backups?: number;
  any?: string; // material: the label of the choice that leaves it to staff
  board?: boolean;
}

export interface FormSpec {
  title: string;
  intro?: string;
  terms?: string;
  fields: FormField[];
}

export interface Material {
  name: string;
  label?: string; // what people read when it is not the name
  id?: string; // its uuid in Prusa's Materials extension
  photo?: boolean; // a preview is served at /material-images/<id>
  url?: string;
  type?: string;
  color?: string;
  spools?: number;
  grams?: number;
  loaded?: number;
  in_stock: boolean;
  note?: string;
}

export interface Config {
  service_name: string;
  contact: string;
  form: FormSpec;
  materials: Material[];
  any_material: string;
  max_upload_mib: number;
  max_files: number;
  extensions: string[];
  allowed_domains: string[] | null;
  mail: boolean;
  email: string;
  estimates: boolean;
  estimates_note: string;
}

/** An answer: text, a number, a ticked box or a list of choices. */
export type Value = string | number | boolean | string[];
export type Answers = Record<string, Value>;

export interface Draft {
  id: string;
  name: string;
  size: number;
  sha256: string;
}

export interface PartEstimate {
  draft: string;
  name: string;
  state: EstimateState;
  seconds?: number;
  grams?: number;
  detail?: string;
}

export interface FormEstimate {
  id: string;
  done: boolean;
  parts: PartEstimate[];
  seconds: number;
  grams: number;
  partial: boolean;
}

export type EstimateState = 'pending' | 'done' | 'failed' | 'manual' | 'unsupported';

export interface Estimate {
  state: EstimateState;
  seconds?: number;
  grams?: number;
  detail?: string;
  at: string;
}

export interface Answer {
  id: string;
  label: string;
  type: FieldType;
  value: Value;
  text: string;
  board?: boolean;
}

export interface PrintSettings {
  materials?: string[];
  layer_height?: string;
  infill?: string;
  supports?: string;
  copies: number;
  description?: string;
  answers?: Answer[];
  own?: boolean;
}

export interface FileView {
  id: string;
  name: string;
  size: number;
  added_at: string;
  settings?: PrintSettings;
  estimate?: Estimate;
  color?: string; // of its first material
}

/** The bed a part is on, once staff sliced one. */
export interface PublicBed {
  status: string;
  seconds?: number;
  grams?: number;
  parts: number;
  ahead: number;
}

export interface PublicPart {
  name: string;
  copy: number;
  status: string;
  materials: string[];
  bed?: PublicBed;
}

export interface PublicEntry {
  at: string;
  from: 'you' | 'staff' | 'system';
  kind: string;
  text: string;
  status?: string;
}

export interface PublicView {
  id: string;
  label: string;
  title: string;
  name: string;
  email: string;
  group: string;
  status: string;
  status_label: string;
  options: { materials: string[]; needed_by?: string; notes?: string };
  answers: Answer[];
  files: FileView[];
  parts: PublicPart[];
  printed: number;
  total: number;
  estimate?: Estimate;
  timeline: PublicEntry[];
  can_cancel: boolean;
  camera: boolean;
  printer?: string; // the printer the snapshot comes from
  created_at: string;
}

export interface Submitted {
  label: string;
  mailed: boolean;
  confirming: boolean;
  link?: string;
}

/** A model's 3D preview, as the mesh routes answer it. */
export interface PreviewMesh {
  vertices: number[];
  triangles: number[];
  parts: { name?: string; triangles: number }[];
  bounds: { x: number; y: number; z: number };
  simplified: boolean;
  triangles_total: number;
}
