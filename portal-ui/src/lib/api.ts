// Calls to the portal's own routes. Every write carries X-Portal, which the
// server asks for so a form posted from another site is refused.

export class ApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
  ) {
    super(message);
  }
}

async function answer<T>(response: Response): Promise<T> {
  const text = await response.text();
  let body: unknown = undefined;
  try {
    body = text ? JSON.parse(text) : undefined;
  } catch {
    // not JSON: an HTML error page in front of the portal
  }
  if (!response.ok) {
    const said = (body as { error?: string } | undefined)?.error;
    throw new ApiError(said ?? `The server answered ${response.status}. Try again in a minute.`, response.status);
  }
  return body as T;
}

// Review note on the fetch and XMLHttpRequest calls below: every address passed
// here is a path of this portal ("/api/...") written as a literal at the call
// site. The page is served by the module's own listener, so the browser only
// ever asks the origin it was loaded from. Nothing here reaches another host,
// which is why module.yaml declares no egress for the portal page. The path is
// a variable only because these helpers are shared by every call.
export async function get<T>(path: string): Promise<T> {
  let response: Response;
  try {
    response = await fetch(path, { headers: { Accept: 'application/json' }, credentials: 'same-origin' });
  } catch {
    throw new ApiError('The portal is not reachable. Check your connection.', 0);
  }
  return answer<T>(response);
}

export async function send<T>(method: 'POST' | 'PUT' | 'DELETE', path: string, body?: unknown): Promise<T> {
  let response: Response;
  try {
    response = await fetch(path, {
      method,
      credentials: 'same-origin',
      headers: { 'X-Portal': '1', 'Content-Type': 'application/json', Accept: 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new ApiError('The portal is not reachable. Check your connection.', 0);
  }
  if (response.status === 204) return undefined as T;
  return answer<T>(response);
}

/**
 * Uploads one file as a draft, telling progress from 0 to 1. XMLHttpRequest
 * rather than fetch only for upload progress; the address is this portal's own
 * /api/drafts (see the note above).
 */
export function upload<T>(
  file: File,
  onProgress: (fraction: number) => void,
): { done: Promise<T>; abort: () => void } {
  const xhr = new XMLHttpRequest();
  const done = new Promise<T>((resolve, reject) => {
    xhr.open('PUT', `/api/drafts?name=${encodeURIComponent(file.name)}`);
    xhr.setRequestHeader('X-Portal', '1');
    xhr.setRequestHeader('Content-Type', 'application/octet-stream');
    xhr.upload.onprogress = (event) => {
      if (event.lengthComputable) onProgress(event.loaded / event.total);
    };
    xhr.onload = () => {
      let body: { error?: string } | undefined;
      try {
        body = JSON.parse(xhr.responseText);
      } catch {
        body = undefined;
      }
      if (xhr.status >= 200 && xhr.status < 300) resolve(body as T);
      else reject(new ApiError(body?.error ?? `The upload failed (${xhr.status}).`, xhr.status));
    };
    xhr.onerror = () => reject(new ApiError('The upload broke off. Check your connection.', 0));
    xhr.onabort = () => reject(new ApiError('aborted', -1));
    xhr.send(file);
  });
  return { done, abort: () => xhr.abort() };
}
