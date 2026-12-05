import type { Operation } from '@prusa/connect';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { fakeHost, NAMESPACE, ORIGIN } from '../test/fake-api';
import { Api, problemOf } from './api';

const BASE = `/api/v1/modules/${NAMESPACE}`;

describe('Api', () => {
  let made: ReturnType<typeof fakeHost>;
  let api: Api;

  beforeEach(() => {
    made = fakeHost();
    made.call.mockResolvedValue({ ok: true });
    api = new Api(made.host);
  });

  const sent = (n = 0): { operation: Operation; options: { body?: unknown; query?: unknown; onProgress?: unknown } } => {
    const [operation, options] = made.call.mock.calls[n]!;
    return { operation, options: options as { body?: unknown; query?: unknown; onProgress?: unknown } };
  };

  describe('JSON routes', () => {
    it.each([
      ['status', () => api.status(), 'GET', '/status'],
      ['requests', () => api.requests(), 'GET', '/requests'],
      ['request', () => api.request('r1'), 'GET', '/requests/r1'],
      ['form', () => api.form(), 'GET', '/form'],
      ['beds', () => api.beds(), 'GET', '/beds'],
      ['materials', () => api.materials(), 'GET', '/materials'],
      ['fileMesh', () => api.fileMesh('r1', 'f1'), 'GET', '/requests/r1/files/f1/mesh'],
    ] as const)('reads %s', async (_name, run, method, path) => {
      await run();

      const { operation, options } = sent();
      expect(operation).toEqual({
        id: `print-requests ${method} ${path}`,
        method,
        path: `${BASE}${path}`,
        response: 'json',
        anonymous: false,
      });
      expect(options).toEqual({ body: undefined, query: undefined });
    });

    it.each([
      ['decide', () => api.decide('r1', 'approved', 'Looks good'), 'POST', '/requests/r1/decision', { status: 'approved', message: 'Looks good' }],
      ['comment', () => api.comment('r1', 'Hello', false), 'POST', '/requests/r1/comments', { text: 'Hello', public: false }],
      [
        'editParts',
        () => api.editParts('r1', ['PLA Orange'], [{ id: 'p1', dropped: true }]),
        'PATCH',
        '/requests/r1/parts',
        { materials: ['PLA Orange'], parts: [{ id: 'p1', dropped: true }] },
      ],
      ['estimate', () => api.estimate('r1', 3600, 42, 'by hand'), 'POST', '/requests/r1/estimate', { seconds: 3600, grams: 42, detail: 'by hand' }],
      ['autoEstimate', () => api.autoEstimate('r1'), 'POST', '/requests/r1/estimate/auto', {}],
      ['setForm', () => api.setForm({ title: 'T', fields: [] }), 'PUT', '/form', { title: 'T', fields: [] }],
      ['assign', () => api.assign('r1', 'user:bob'), 'POST', '/requests/r1/assign', { assignee: 'user:bob' }],
      ['download', () => api.download('r1', 'f1'), 'POST', '/requests/r1/download', { file_id: 'f1' }],
      ['download all', () => api.download('r1'), 'POST', '/requests/r1/download', { file_id: '' }],
      ['startBed', () => api.startBed('b1', 'd1'), 'POST', '/beds/b1/start', { device: 'd1' }],
      ['startBed on another model', () => api.startBed('b1', 'd1', true), 'POST', '/beds/b1/start', { device: 'd1', any_model: true }],
      ['reviewBed', () => api.reviewBed('b1', ['r1/p1'], 'warped'), 'POST', '/beds/b1/review', { reprint: ['r1/p1'], note: 'warped' }],
      ['bedProject', () => api.bedProject('b1'), 'POST', '/beds/b1/project', { fresh: false }],
      ['bedProject fresh', () => api.bedProject('b1', true), 'POST', '/beds/b1/project', { fresh: true }],
      ['projectLink', () => api.projectLink('b1'), 'POST', '/beds/b1/project/download', {}],
      [
        'dropPart',
        () => api.dropPart('b1', 'r1', 'p1', 'again', true),
        'POST',
        '/beds/b1/parts/r1/p1/drop',
        { outcome: 'again', cancel_on_printer: true },
      ],
      ['archiveBed', () => api.archiveBed('b1'), 'POST', '/beds/b1/archive', {}],
      ['finishBed', () => api.finishBed('b1'), 'POST', '/beds/b1/finish', {}],
      ['resetBed', () => api.resetBed('b1'), 'POST', '/beds/b1/reset', {}],
    ] as const)('sends %s as JSON', async (_name, run, method, path, body) => {
      await run();

      const { operation, options } = sent();
      expect(operation).toEqual({
        id: `print-requests ${method} ${path}`,
        method,
        path: `${BASE}${path}`,
        body: 'application/json',
        response: 'json',
        anonymous: false,
      });
      expect(options.body).toEqual(body);
    });

    it('deletes the profile with no body', async () => {
      await api.dropProfile();

      expect(sent().operation).toMatchObject({ method: 'DELETE', path: `${BASE}/profile` });
      expect(sent().operation.body).toBeUndefined();
    });

    it('answers what the transport answers', async () => {
      made.call.mockResolvedValueOnce({ requests: [{ id: 'r1' }], statuses: [] });

      await expect(api.requests()).resolves.toEqual({ requests: [{ id: 'r1' }], statuses: [] });
    });

    it('passes a refusal on as it came', async () => {
      const refusal = Object.assign(new Error('Forbidden'), { problem: { detail: 'Staff only.' } });
      made.call.mockRejectedValueOnce(refusal);

      await expect(api.decide('r1', 'approved', '')).rejects.toBe(refusal);
    });

    it('escapes ids in the path', async () => {
      await api.request('a/b c');
      await api.dropPart('bed 1', 'r/1', 'p?1', 'dropped', false);

      expect(sent(0).operation.path).toBe(`${BASE}/requests/a%2Fb%20c`);
      expect(sent(1).operation.path).toBe(`${BASE}/beds/bed%201/parts/r%2F1/p%3F1/drop`);
    });

    it('asks for candidates of a material only when one is given', async () => {
      await api.candidates('');
      await api.candidates('PLA Orange');

      expect(sent(0).options.query).toBeUndefined();
      expect(sent(0).operation.path).toBe(`${BASE}/candidates`);
      expect(sent(1).options.query).toEqual({ material: 'PLA Orange' });
    });

    it('creates a bed with no id and replaces one with an id', async () => {
      const input = { name: 'Bed', material: 'PLA', note: '', parts: [{ request_id: 'r1', part_id: 'p1' }] };
      await api.saveBed('', input);
      await api.saveBed('b1', input);

      expect(sent(0).operation).toMatchObject({ method: 'POST', path: `${BASE}/beds` });
      expect(sent(1).operation).toMatchObject({ method: 'PUT', path: `${BASE}/beds/b1` });
      expect(sent(0).options.body).toEqual(input);
    });
  });

  describe('uploads', () => {
    const model = new File(['solid'], 'gear.stl');
    const progress = vi.fn();

    it('uploads a model to a request with its copies', async () => {
      await api.uploadRequestFile('r1', model, 3, progress);

      const { operation, options } = sent();
      expect(operation).toEqual({
        id: 'print-requests attach-request-file',
        method: 'PUT',
        path: `${BASE}/requests/r1/files`,
        body: 'application/octet-stream',
        response: 'json',
        anonymous: false,
        longRunning: true,
      });
      expect(options).toEqual({ body: model, query: { name: 'gear.stl', copies: '3' }, onProgress: progress });
    });

    it('uploads the PrusaSlicer profile', async () => {
      const ini = new File(['; config'], 'my profile.ini');
      await api.uploadProfile(ini);

      const { operation, options } = sent();
      expect(operation).toMatchObject({ id: 'print-requests set-profile', method: 'PUT', path: `${BASE}/profile`, body: 'application/octet-stream' });
      expect(operation.longRunning).toBeUndefined();
      expect(options).toEqual({ body: ini, query: { name: 'my profile.ini' } });
    });

    it('uploads a bed’s project and G-code as raw bodies', async () => {
      const project = new File(['zip'], 'bed-b1.3mf');
      const gcode = new File(['G1'], 'bed-b1.bgcode');
      await api.uploadProject('b1', project, progress);
      await api.uploadGcode('b1', gcode, progress);

      expect(sent(0).operation).toMatchObject({
        id: 'print-requests upload-bed-project',
        method: 'PUT',
        path: `${BASE}/beds/b1/project`,
        longRunning: true,
      });
      expect(sent(0).options).toEqual({ body: project, query: { name: 'bed-b1.3mf' }, onProgress: progress });
      expect(sent(1).operation).toMatchObject({
        id: 'print-requests upload-gcode',
        method: 'PUT',
        path: `${BASE}/beds/b1/gcode`,
        longRunning: true,
      });
      expect(sent(1).options).toEqual({ body: gcode, query: { name: 'bed-b1.bgcode' }, onProgress: progress });
    });
  });

  describe('addresses', () => {
    it('gives PrusaSlicer the module’s PrusaLink address on the server', () => {
      expect(api.prusaSlicerUrl()).toBe(`${ORIGIN}${BASE}/prusaslicer/`);
    });

    it('drops a trailing slash of the server address', () => {
      const withSlash = new Api(fakeHost({ url: `${ORIGIN}/` }).host);

      expect(withSlash.prusaSlicerUrl()).toBe(`${ORIGIN}${BASE}/prusaslicer/`);
    });

    it('uses the page’s origin when the client has no address', () => {
      const local = new Api(fakeHost({ url: '' }).host);

      expect(local.prusaSlicerUrl()).toBe(`${location.origin}${BASE}/prusaslicer/`);
    });

    it('serves a material’s photo and a camera on the server', () => {
      expect(api.imageUrl('a b/c')).toBe(`${ORIGIN}${BASE}/materials/images/a%20b%2Fc`);
      expect(api.cameraUrl('Cam 1', 'stream')).toBe(`${ORIGIN}/api/v1/cameras/Cam%201/stream`);
      expect(api.cameraUrl('Cam 1', 'snapshot')).toBe(`${ORIGIN}/api/v1/cameras/Cam%201/snapshot`);
    });

    it('answers a relative address without a server address', () => {
      const relative = new Api(fakeHost({ url: null }).host);

      expect(relative.imageUrl('m1')).toBe(`${BASE}/materials/images/m1`);
      expect(relative.cameraUrl('c', 'snapshot')).toBe('/api/v1/cameras/c/snapshot');
    });
  });

  describe('cameras', () => {
    it('lists the cameras by printer, those that can show something', async () => {
      made.call.mockResolvedValueOnce({
        items: [
          { name: 'top', device_id: 'd1', stream: true, snapshot: false, serving: false },
          { name: 'none', device_id: 'd2', stream: false, snapshot: false, serving: true },
          { name: 'loose', device_id: '', stream: true, snapshot: true, serving: true },
          { name: 'still', device_id: 'd3', stream: false, snapshot: true, serving: false },
        ],
      });

      const cameras = await api.cameras();

      expect(sent().operation).toEqual({ id: 'list-cameras', method: 'GET', path: '/api/v1/cameras', response: 'json', anonymous: false });
      expect([...cameras.entries()]).toEqual([
        ['d1', { name: 'top', stream: true, snapshot: false }],
        ['d3', { name: 'still', stream: false, snapshot: true }],
      ]);
    });

    it('prefers the camera that is serving, whatever the order', async () => {
      made.call.mockResolvedValueOnce({
        items: [
          { name: 'first', device_id: 'd1', stream: true, snapshot: true, serving: false },
          { name: 'serving', device_id: 'd1', stream: false, snapshot: true, serving: true },
          { name: 'late', device_id: 'd1', stream: true, snapshot: true, serving: false },
        ],
      });

      expect((await api.cameras()).get('d1')?.name).toBe('serving');
    });

    it('answers no cameras for an empty page', async () => {
      made.call.mockResolvedValueOnce({});

      expect((await api.cameras()).size).toBe(0);
    });
  });
});

describe('problemOf', () => {
  it('reads the detail of a problem the transport attached', () => {
    expect(problemOf({ problem: { detail: 'The bed is printing.' } })).toBe('The bed is printing.');
  });

  it('reads a detail on the error itself', () => {
    expect(problemOf({ detail: 'No such request.' })).toBe('No such request.');
    expect(problemOf(Object.assign(new Error('409'), { detail: 'Taken.' }))).toBe('Taken.');
  });

  it('prefers the problem’s detail', () => {
    expect(problemOf({ detail: 'outer', problem: { detail: 'inner' } })).toBe('inner');
  });

  it('falls back to an error’s message', () => {
    expect(problemOf(new Error('Network down'))).toBe('Network down');
    expect(problemOf(Object.assign(new Error('Bad gateway'), { detail: '' }))).toBe('Bad gateway');
    expect(problemOf(Object.assign(new Error('Odd'), { problem: { detail: 42 } }))).toBe('Odd');
  });

  it('draws anything else as text', () => {
    expect(problemOf('plain words')).toBe('plain words');
    expect(problemOf(null)).toBe('null');
    expect(problemOf(undefined)).toBe('undefined');
    expect(problemOf(404)).toBe('404');
    expect(problemOf({})).toBe('[object Object]');
  });
});
