// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { mockFetch } from '../test/render'
import { api, ApiError, del, get, post, seg, UNAUTHORIZED_EVENT } from './client'
import { NEW_BUILD_EVENT, resetBuildNotice } from '../lib/build'

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

function stubFetch(handler: (url: string, init?: RequestInit) => Response) {
  const calls: { url: string; init?: RequestInit }[] = []
  vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
    calls.push({ url: String(input), init })
    return handler(String(input), init)
  })
  return calls
}

const cleanups: (() => void)[] = []
afterEach(() => {
  vi.unstubAllGlobals()
  for (const c of cleanups.splice(0)) c()
})

describe('api client', () => {
  it('announces a newer build named by the server (a tab opened before a deploy)', async () => {
    document.head.innerHTML = '<script type="module" src="/assets/index-Old111.js"></script>'
    const seen = vi.fn()
    window.addEventListener(NEW_BUILD_EVENT, seen)
    cleanups.push(() => {
      window.removeEventListener(NEW_BUILD_EVENT, seen)
      resetBuildNotice()
      document.head.innerHTML = ''
    })
    stubFetch(() => new Response('{}', { status: 200, headers: { 'X-Kanban-Build': 'index-Old111.js' } }))
    await get('/me')
    expect(seen).not.toHaveBeenCalled()
    stubFetch(() => new Response('{}', { status: 200, headers: { 'X-Kanban-Build': 'index-New222.js' } }))
    await get('/me')
    expect(seen).toHaveBeenCalledTimes(1)
  })
  it('sends the CSRF header and JSON bodies under /api', async () => {
    const calls = stubFetch(() => json(200, { id: 1 }))
    await expect(post('/projects', { name: 'x' })).resolves.toEqual({ id: 1 })
    const { url, init } = calls[0]!
    expect(url).toBe('/api/projects')
    expect(init?.method).toBe('POST')
    expect(init?.body).toBe('{"name":"x"}')
    expect(init?.credentials).toBe('same-origin')
    expect(init?.headers).toMatchObject({ 'X-Requested-With': 'kanban', 'Content-Type': 'application/json' })
  })
  it('uses GET without a body and returns undefined for empty responses', async () => {
    const calls = stubFetch(() => new Response(null, { status: 204 }))
    await expect(del('/me/tokens/1')).resolves.toBeUndefined()
    await get('/me')
    expect(calls[0]?.init?.method).toBe('DELETE')
    expect(calls[1]?.init).toMatchObject({ method: 'GET', body: undefined })
  })
  it('maps error responses to ApiError with code and message', async () => {
    stubFetch(() => json(409, { error: 'key_taken', message: 'key already exists' }))
    const err = await api('/projects', { body: {} }).catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 409, code: 'key_taken', message: 'key already exists' })
  })
  it('falls back to "internal" for non-JSON errors', async () => {
    stubFetch(() => new Response('<html>bad gateway</html>', { status: 502, statusText: 'Bad Gateway' }))
    await expect(get('/projects')).rejects.toMatchObject({ status: 502, code: 'internal', message: 'Bad Gateway' })
  })
  it('announces 401s, except for the login probes', async () => {
    stubFetch(() => json(401, { error: 'unauthorized' }))
    const seen = vi.fn()
    window.addEventListener(UNAUTHORIZED_EVENT, seen)
    await get('/projects').catch(() => {})
    expect(seen).toHaveBeenCalledTimes(1)
    await get('/me').catch(() => {})
    await post('/auth/login', {}).catch(() => {})
    expect(seen).toHaveBeenCalledTimes(1)
    window.removeEventListener(UNAUTHORIZED_EVENT, seen)
  })
  it('encodes path segments', () => {
    expect(seg('a/b c')).toBe('a%2Fb%20c')
    expect(seg(42)).toBe('42')
  })
  it('test helper mockFetch answers by route', async () => {
    const { fn, calls } = mockFetch({ 'GET /api/x': { ok: true } })
    vi.stubGlobal('fetch', fn)
    await expect(get('/x')).resolves.toEqual({ ok: true })
    await expect(get('/missing')).rejects.toMatchObject({ status: 404 })
    expect(calls.map((c) => c.url)).toEqual(['/api/x', '/api/missing'])
  })
})
