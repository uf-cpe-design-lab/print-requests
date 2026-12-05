// A host as the app hands it over, with a transport that answers nothing,
// and the module's Api on it with every route replaced by a mock. A page
// under test reads the Api through heldApi(), as it does in the app.
import type { Operation } from '@prusa/connect';
import type { Device } from '@prusa/connect-ui/domain';
import type { ModuleHost } from '@prusa/connect-ui/slots';
import { vi, type Mock } from 'vitest';

import type { Api } from '../lib/api';
import { heldApi, holdHost } from '../lib/host';
import { formAnswer, request, status } from './fixtures';

export const NAMESPACE = 'print-requests';
export const ORIGIN = 'https://connect.example.edu';

/** A host; `url: null` stands for a client with no address of its own. */
export const fakeHost = ({ devices = [] as Device[], url = ORIGIN as string | null } = {}) => {
  const controller = new AbortController();
  const call = vi.fn(async (operation: Operation, _options?: unknown): Promise<unknown> => {
    throw new Error(`no answer for ${operation.method} ${operation.path}`);
  });
  const fleet = {
    devices,
    loading: false,
    loaded: true,
    error: undefined,
    device: (id: string) => devices.find((d) => d.id === id),
  };
  const host = {
    client: { url: url ?? undefined, transport: { call } },
    namespace: NAMESPACE,
    signal: controller.signal,
    fleet,
  } as unknown as ModuleHost;

  return { host, call, controller };
};

const READS = {
  status: () => Promise.resolve(status()),
  requests: () => Promise.resolve({ requests: [], statuses: [] }),
  request: () => Promise.resolve(request()),
  form: () => Promise.resolve(formAnswer()),
  materials: () => Promise.resolve({ catalog: { ready: true, choices: [] }, any_material: '*' }),
  beds: () => Promise.resolve({ beds: [] }),
  candidates: () => Promise.resolve({ candidates: [] }),
  cameras: () => Promise.resolve(new Map()),
  fileMesh: () => new Promise(() => undefined),
} as const;

const WRITES = [
  'decide',
  'comment',
  'editParts',
  'estimate',
  'autoEstimate',
  'setForm',
  'assign',
  'download',
  'saveBed',
  'startBed',
  'reviewBed',
  'bedProject',
  'projectLink',
  'dropPart',
  'archiveBed',
  'finishBed',
  'resetBed',
  'uploadRequestFile',
  'uploadProfile',
  'dropProfile',
  'uploadProject',
  'uploadGcode',
] as const;

type Route = keyof typeof READS | (typeof WRITES)[number];

type Fn = (...args: never[]) => unknown;

/** The Api, with each route a mock the test can answer and inspect. */
export type FakeApi = Omit<Api, Route> & { [K in Route]: Api[K] extends Fn ? Mock<Api[K]> : never };

/**
 * Holds a fake host for the module and answers every read with an empty or
 * example record. A write a test did not answer fails, so nothing passes by
 * accident.
 */
export const holdFakeApi = (options: Parameters<typeof fakeHost>[0] = {}) => {
  const made = fakeHost(options);
  holdHost(made.host);
  const api = heldApi();
  const spy = vi.spyOn as unknown as (target: object, name: string) => Mock;

  for (const [name, answer] of Object.entries(READS)) spy(api, name).mockImplementation(answer);
  for (const name of WRITES) {
    spy(api, name).mockImplementation(() => Promise.reject(new Error(`${name} was not expected`)));
  }

  return { ...made, api: api as unknown as FakeApi };
};

