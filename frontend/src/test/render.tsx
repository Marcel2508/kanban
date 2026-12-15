// Renders components with the app's providers (query cache seeded with a signed-in user).

import { cleanup, render, type RenderOptions } from '@testing-library/react'
import { afterEach } from 'vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactElement, ReactNode } from 'react'
import { MemoryRouter } from 'react-router'
import { qk, type Lang, type Me } from '../api'
import { I18nProvider } from '../i18n'
import { me as meFixture } from './fixtures'

// Unmount between tests (vitest runs without globals, so RTL cannot register this itself).
afterEach(cleanup)

// jsdom lacks layout APIs the UI calls.
if (typeof Element !== 'undefined' && !Element.prototype.scrollIntoView) Element.prototype.scrollIntoView = () => {}

export interface ProviderOptions {
  lang?: Lang
  me?: Me | null
  route?: string
  client?: QueryClient
}

export function testQueryClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity }, mutations: { retry: false } } })
}

export function renderWithProviders(ui: ReactElement, { lang = 'en', me = meFixture(), route = '/', client = testQueryClient(), ...rest }: ProviderOptions & RenderOptions = {}) {
  client.setQueryData(qk.me, me)
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[route]}>
        <I18nProvider lang={lang}>{children}</I18nProvider>
      </MemoryRouter>
    </QueryClientProvider>
  )
  return { client, ...render(ui, { wrapper: Wrapper, ...rest }) }
}

/** A fetch stub answering JSON per "METHOD /api/path"; records every call. */
export function mockFetch(routes: Record<string, unknown | ((init: RequestInit | undefined) => unknown)>) {
  const calls: { method: string; url: string; init?: RequestInit }[] = []
  const fn = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    const method = init?.method ?? 'GET'
    calls.push({ method, url, init })
    const route = routes[`${method} ${url}`] ?? routes[url]
    if (route === undefined) return new Response(JSON.stringify({ error: 'not_found', message: url }), { status: 404 })
    // a route function may return a Promise: a test can hold the answer back until it resolves it
    const body = await (typeof route === 'function' ? (route as (i: RequestInit | undefined) => unknown)(init) : route)
    if (body instanceof Response) return body
    return new Response(body === null ? '' : JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } })
  }
  return { fn, calls }
}
