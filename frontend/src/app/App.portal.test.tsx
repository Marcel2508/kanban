// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { BrowserRouter } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { me, user } from '../test/fixtures'
import { mockFetch, testQueryClient } from '../test/render'
import App from './App'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  window.history.replaceState(null, '', '/')
})

const customer = me({ user: user({ id: 50, name: 'Clara Berg', customer_id: 7, customer_name: 'Acme' }), projects: [] })

describe('customer accounts in the app', () => {
  it('an invitation link signs in and lands in the portal, which only calls portal and account routes', async () => {
    let signedIn = false
    const f = mockFetch({
      'GET /api/me': () => (signedIn ? customer : new Response(JSON.stringify({ error: 'unauthorized' }), { status: 401 })),
      'GET /api/setup': { needed: false, app_name: 'Kanban' },
      'GET /api/theme': { app_name: 'Kanban', accent: '#5b5bd6', logo_url: null },
      'GET /api/auth/oidc/config': { enabled: false, password_login: true },
      'GET /api/auth/password/token?token=abc': { purpose: 'invite', name: 'Clara Berg', email: 'clara@acme.test', customer: 'Acme' },
      'POST /api/auth/password/reset': () => { signedIn = true; return { ok: true } },
      'GET /api/portal/projects': [{ key: 'SUP', name: 'Support' }],
      'GET /api/portal/tickets?state=open': [],
    })
    vi.stubGlobal('fetch', f.fn)
    window.history.replaceState(null, '', '/set-password?token=abc')
    render(<QueryClientProvider client={testQueryClient()}><BrowserRouter><App /></BrowserRouter></QueryClientProvider>)
    expect(await screen.findByRole('heading', { name: 'Welcome, Clara Berg' })).toBeTruthy()
    // the token left the address bar at once
    expect(window.location.search).toBe('')
    fireEvent.change(screen.getByLabelText(/^New password/), { target: { value: 'secret-pass-1' } })
    fireEvent.change(screen.getByLabelText('Repeat password'), { target: { value: 'secret-pass-1' } })
    fireEvent.click(screen.getByRole('button', { name: 'Choose a password' }))
    expect(await screen.findByRole('heading', { name: 'Your tickets' })).toBeTruthy()
    expect(window.location.pathname).toBe('/portal')
    expect(screen.queryByText('This link is invalid or has expired.')).toBeNull()
    await waitFor(() => expect(f.calls.some((c) => c.url.startsWith('/api/portal/tickets'))).toBe(true))
    const foreign = f.calls.map((c) => c.url).filter((u) => !/^\/api\/(me|theme|setup|auth\/|portal\/)/.test(u))
    expect(foreign).toEqual([])
  })
})
