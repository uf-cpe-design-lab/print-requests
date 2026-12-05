// The module's own routes, called through the client the host handed over, so
// every call carries the session the browser already holds. Written by hand
// rather than generated, because the routes are few.
import type { Operation } from '@prusa/connect';
import type { ModuleHost } from '@prusa/connect-ui/slots';

import type {
  Bed,
  BedProject,
  BedInput,
  Candidate,
  Catalog,
  FormAnswer,
  FormSpec,
  PartChange,
  PreviewMesh,
  RequestView,
  Status,
  Summary,
} from './types';

type Method = 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';

export class Api {
  readonly #host: ModuleHost;

  constructor(host: ModuleHost) {
    this.#host = host;
  }

  #call<T>(method: Method, path: string, body?: unknown, query?: Record<string, string>): Promise<T> {
    const operation: Operation = {
      id: `print-requests ${method} ${path}`,
      method,
      path: `/api/v1/modules/${this.#host.namespace}${path}`,
      ...(body === undefined ? {} : { body: 'application/json' }),
      response: 'json',
      anonymous: false,
    };

    return this.#host.client.transport.call<T>(operation, { body, query });
  }

  status = () => this.#call<Status>('GET', '/status');
  requests = () => this.#call<{ requests: Summary[]; statuses: string[] }>('GET', '/requests');
  request = (id: string) => this.#call<RequestView>('GET', `/requests/${encodeURIComponent(id)}`);
  decide = (id: string, status: string, message: string) =>
    this.#call<RequestView>('POST', `/requests/${encodeURIComponent(id)}/decision`, { status, message });
  comment = (id: string, text: string, isPublic: boolean) =>
    this.#call<RequestView>('POST', `/requests/${encodeURIComponent(id)}/comments`, { text, public: isPublic });
  editParts = (id: string, materials: string[] | undefined, parts: PartChange[]) =>
    this.#call<RequestView>('PATCH', `/requests/${encodeURIComponent(id)}/parts`, { materials, parts });
  estimate = (id: string, seconds: number, grams: number, detail: string) =>
    this.#call<RequestView>('POST', `/requests/${encodeURIComponent(id)}/estimate`, { seconds, grams, detail });
  autoEstimate = (id: string) => this.#call<RequestView>('POST', `/requests/${encodeURIComponent(id)}/estimate/auto`, {});
  form = () => this.#call<FormAnswer>('GET', '/form');
  setForm = (spec: FormSpec) => this.#call<{ form: FormSpec }>('PUT', '/form', spec);
  assign = (id: string, assignee: string) =>
    this.#call<RequestView>('POST', `/requests/${encodeURIComponent(id)}/assign`, { assignee });
  fileMesh = (id: string, fileId: string) =>
    this.#call<PreviewMesh>('GET', `/requests/${encodeURIComponent(id)}/files/${encodeURIComponent(fileId)}/mesh`);
  download = (id: string, fileId = '') =>
    this.#call<{ url: string }>('POST', `/requests/${encodeURIComponent(id)}/download`, { file_id: fileId });

  candidates = (material: string) =>
    this.#call<{ candidates: Candidate[] }>('GET', '/candidates', undefined, material ? { material } : undefined);
  beds = () => this.#call<{ beds: Bed[] }>('GET', '/beds');
  saveBed = (id: string, input: BedInput) =>
    id ? this.#call<Bed>('PUT', `/beds/${encodeURIComponent(id)}`, input) : this.#call<Bed>('POST', '/beds', input);
  /** anyModel sends G-code sliced for another printer model, after the warning. */
  startBed = (id: string, device: string, anyModel = false) =>
    this.#call<Bed>('POST', `/beds/${encodeURIComponent(id)}/start`, anyModel ? { device, any_model: true } : { device });
  reviewBed = (id: string, reprint: string[], note: string) =>
    this.#call<Bed>('POST', `/beds/${encodeURIComponent(id)}/review`, { reprint, note });
  /** Writes the bed's PrusaSlicer project, or hands out the one staff saved, and answers a link to it. */
  bedProject = (id: string, fresh = false) =>
    this.#call<{ url: string; project: BedProject }>('POST', `/beds/${encodeURIComponent(id)}/project`, { fresh });
  projectLink = (id: string) => this.#call<{ url: string }>('POST', `/beds/${encodeURIComponent(id)}/project/download`, {});
  dropPart = (bedId: string, requestId: string, partId: string, outcome: 'dropped' | 'again', cancelOnPrinter: boolean) =>
    this.#call<Bed>(
      'POST',
      `/beds/${encodeURIComponent(bedId)}/parts/${encodeURIComponent(requestId)}/${encodeURIComponent(partId)}/drop`,
      { outcome, cancel_on_printer: cancelOnPrinter },
    );
  archiveBed = (id: string) => this.#call<Bed>('POST', `/beds/${encodeURIComponent(id)}/archive`, {});
  finishBed = (id: string) => this.#call<Bed>('POST', `/beds/${encodeURIComponent(id)}/finish`, {});
  resetBed = (id: string) => this.#call<Bed>('POST', `/beds/${encodeURIComponent(id)}/reset`, {});

  materials = () => this.#call<{ catalog: Catalog; any_material: string }>('GET', '/materials');

  /** Uploads a model to a request, reporting progress; it adds copies parts. */
  uploadRequestFile(id: string, file: File, copies: number, onProgress?: (sent: number, total: number) => void): Promise<RequestView> {
    const operation: Operation = {
      id: 'print-requests attach-request-file',
      method: 'PUT',
      path: `/api/v1/modules/${this.#host.namespace}/requests/${encodeURIComponent(id)}/files`,
      body: 'application/octet-stream',
      response: 'json',
      anonymous: false,
      longRunning: true,
    };

    return this.#host.client.transport.call<RequestView>(operation, {
      body: file,
      query: { name: file.name, copies: String(copies) },
      onProgress,
    });
  }

  /** Uploads the PrusaSlicer profile, the .ini PrusaSlicer exports. */
  uploadProfile(file: File): Promise<{ name: string; summary: string }> {
    const operation: Operation = {
      id: 'print-requests set-profile',
      method: 'PUT',
      path: `/api/v1/modules/${this.#host.namespace}/profile`,
      body: 'application/octet-stream',
      response: 'json',
      anonymous: false,
    };

    return this.#host.client.transport.call(operation, { body: file, query: { name: file.name } });
  }

  dropProfile = () => this.#call<Record<string, never>>('DELETE', '/profile');

  /** Uploads the project staff saved from PrusaSlicer, as the raw body. */
  uploadProject(id: string, file: File, onProgress?: (sent: number, total: number) => void): Promise<Bed> {
    const operation: Operation = {
      id: 'print-requests upload-bed-project',
      method: 'PUT',
      path: `/api/v1/modules/${this.#host.namespace}/beds/${encodeURIComponent(id)}/project`,
      body: 'application/octet-stream',
      response: 'json',
      anonymous: false,
      longRunning: true,
    };

    return this.#host.client.transport.call<Bed>(operation, { body: file, query: { name: file.name }, onProgress });
  }

  /** The address staff paste into PrusaSlicer as a PrusaLink printer. */
  prusaSlicerUrl(): string {
    const origin = this.#host.client.url || location.origin;
    return `${origin.replace(/\/$/, '')}/api/v1/modules/${this.#host.namespace}/prusaslicer/`;
  }

  /** Uploads a bed's G-code as the raw body, reporting progress. */
  uploadGcode(id: string, file: File, onProgress?: (sent: number, total: number) => void): Promise<Bed> {
    const operation: Operation = {
      id: 'print-requests upload-gcode',
      method: 'PUT',
      path: `/api/v1/modules/${this.#host.namespace}/beds/${encodeURIComponent(id)}/gcode`,
      body: 'application/octet-stream',
      response: 'json',
      anonymous: false,
      longRunning: true,
    };

    return this.#host.client.transport.call<Bed>(operation, { body: file, query: { name: file.name }, onProgress });
  }

  /** The cameras of the fleet by printer, for the Beds tab. */
  async cameras(): Promise<Map<string, { name: string; stream: boolean; snapshot: boolean }>> {
    const operation: Operation = { id: 'list-cameras', method: 'GET', path: '/api/v1/cameras', response: 'json', anonymous: false };
    const page = await this.#host.client.transport.call<{
      items: { name: string; device_id: string; stream: boolean; snapshot: boolean; serving: boolean }[];
    }>(operation, {});
    const out = new Map<string, { name: string; stream: boolean; snapshot: boolean }>();

    for (const camera of page.items ?? []) {
      if (camera.device_id && (camera.stream || camera.snapshot) && (!out.has(camera.device_id) || camera.serving)) {
        out.set(camera.device_id, { name: camera.name, stream: camera.stream, snapshot: camera.snapshot });
      }
    }

    return out;
  }

  /** The address of a material's preview, by its uuid in the Materials extension. */
  imageUrl(id: string): string {
    return `${this.#host.client.url ?? ''}/api/v1/modules/${this.#host.namespace}/materials/images/${encodeURIComponent(id)}`;
  }

  /** The address of a camera's live view or still image on this server. */
  cameraUrl(name: string, kind: 'stream' | 'snapshot'): string {
    return `${this.#host.client.url ?? ''}/api/v1/cameras/${encodeURIComponent(name)}/${kind}`;
  }
}

/** The message of a refusal, for a person to read. */
export const problemOf = (error: unknown): string => {
  if (error && typeof error === 'object') {
    const detail = (error as { detail?: unknown; problem?: { detail?: unknown } }).problem?.detail ?? (error as { detail?: unknown }).detail;
    if (typeof detail === 'string' && detail) return detail;
    if (error instanceof Error) return error.message;
  }

  return String(error);
};
