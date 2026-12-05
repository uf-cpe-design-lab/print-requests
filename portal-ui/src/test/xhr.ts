// An XMLHttpRequest the test drives: uploads go through it in api.upload.
import { vi } from 'vitest';

export class FakeXHR {
  static all: FakeXHR[] = [];
  /** When set, every upload answers this on its own, a tick after it is sent. */
  static auto: ((xhr: FakeXHR) => { status: number; body?: unknown } | undefined) | undefined;

  method = '';
  url = '';
  headers: Record<string, string> = {};
  sent: unknown;
  status = 0;
  responseText = '';
  aborted = false;
  upload: { onprogress: ((event: ProgressEvent) => void) | null } = { onprogress: null };
  onload: (() => void) | null = null;
  onerror: (() => void) | null = null;
  onabort: (() => void) | null = null;

  constructor() {
    FakeXHR.all.push(this);
  }

  open(method: string, url: string) {
    this.method = method;
    this.url = url;
  }

  setRequestHeader(name: string, value: string) {
    this.headers[name] = value;
  }

  send(body: unknown) {
    this.sent = body;
    const answer = FakeXHR.auto?.(this);
    if (answer) setTimeout(() => this.respond(answer.status, answer.body), 0);
  }

  abort() {
    this.aborted = true;
    this.onabort?.();
  }

  progress(loaded: number, total: number, lengthComputable = true) {
    this.upload.onprogress?.({ loaded, total, lengthComputable } as ProgressEvent);
  }

  respond(status: number, body?: unknown) {
    if (this.aborted) return;
    this.status = status;
    this.responseText = body === undefined ? '' : typeof body === 'string' ? body : JSON.stringify(body);
    this.onload?.();
  }

  fail() {
    this.onerror?.();
  }

  get file(): File | undefined {
    return this.sent instanceof File ? this.sent : undefined;
  }
}

export function mockXHR() {
  FakeXHR.all = [];
  FakeXHR.auto = undefined;
  vi.stubGlobal('XMLHttpRequest', FakeXHR);
  return FakeXHR;
}

/** Answers every upload with a draft named after the file. */
export function autoDrafts() {
  let n = 0;
  FakeXHR.auto = (xhr) => {
    n += 1;
    const name = decodeURIComponent(xhr.url.split('name=')[1] ?? '');
    return { status: 200, body: { id: `draft-${n}`, name, size: xhr.file?.size ?? 0, sha256: 'abc' } };
  };
}
