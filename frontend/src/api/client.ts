// Low-level HTTP client for the Go API. All requests go through api(): it adds the
// CSRF header the backend requires for cookie-authenticated mutations, maps error
// responses to ApiError and announces expired sessions and a newer build on the server.

import { BUILD_HEADER, noteServerBuild } from '../lib/build'

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

/** Dispatched on window when a request returns 401 (session expired or revoked). */
export const UNAUTHORIZED_EVENT = 'kanban:unauthorized'

/** Sent with every request; the backend rejects cookie-authenticated mutations without it (CSRF guard). */
const CSRF_HEADER = { 'X-Requested-With': 'kanban' }

export interface RequestOptions {
  method?: string
  /** JSON body */
  body?: unknown
  /** multipart body (uploads); takes precedence over `body` */
  form?: FormData
}

/** Requests that legitimately answer 401 while logged out (must not trigger the logout event). */
function isAuthProbe(path: string) {
  return path.startsWith('/auth/') || path === '/me'
}

export async function api<T = unknown>(path: string, opts: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = { ...CSRF_HEADER }
  let body: BodyInit | undefined
  if (opts.form) {
    body = opts.form
  } else if (opts.body !== undefined) {
    headers['Content-Type'] = 'application/json'
    body = JSON.stringify(opts.body)
  }
  const res = await fetch('/api' + path, {
    method: opts.method ?? (body ? 'POST' : 'GET'),
    headers,
    body,
    credentials: 'same-origin',
  })
  noteServerBuild(res.headers?.get(BUILD_HEADER) ?? null)
  if (!res.ok) {
    let code = 'internal'
    let message = res.statusText
    try {
      const j = (await res.json()) as { error?: string; message?: string }
      code = j.error ?? code
      message = j.message ?? message
    } catch {
      /* not JSON */
    }
    if (res.status === 401 && !isAuthProbe(path)) window.dispatchEvent(new Event(UNAUTHORIZED_EVENT))
    throw new ApiError(res.status, code, message)
  }
  const text = await res.text()
  return (text ? JSON.parse(text) : undefined) as T
}

export const get = <T,>(path: string) => api<T>(path)
export const post = <T,>(path: string, body?: unknown) => api<T>(path, { method: 'POST', body: body ?? {} })
export const patch = <T,>(path: string, body: unknown) => api<T>(path, { method: 'PATCH', body })
export const put = <T,>(path: string, body: unknown) => api<T>(path, { method: 'PUT', body })
export const del = <T,>(path: string) => api<T>(path, { method: 'DELETE' })

/** Multipart upload of one or more files under the field name "file". */
export function upload<T>(path: string, files: { file: File; name?: string }[]): Promise<T> {
  const form = new FormData()
  for (const f of files) form.append('file', f.file, f.name ?? f.file.name)
  return api<T>(path, { method: 'POST', form })
}

/** Encodes one path segment (keys and names are user-influenced). */
export const seg = (s: string | number) => encodeURIComponent(String(s))
