// @vitest-environment jsdom
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mockFetch, renderWithProviders } from '../../test/render'
import { ForgotPassword, SetPasswordPage } from './AccountPages'

let f: ReturnType<typeof mockFetch>
beforeEach(() => {
  f = mockFetch({
    'POST /api/auth/password/token': (init?: RequestInit) => JSON.parse(String(init?.body)).token === 'abc'
      ? { purpose: 'invite', name: 'Clara Berg', email: 'clara@acme.test', customer: 'Acme' }
      : new Response(JSON.stringify({ error: 'token_invalid', message: 'invalid' }), { status: 400 }),
    'POST /api/auth/password/reset': { ok: true },
    'POST /api/auth/password/forgot': { ok: true },
  })
  vi.stubGlobal('fetch', f.fn)
})
afterEach(() => {
  vi.unstubAllGlobals()
  window.history.replaceState(null, '', '/')
})

describe('account pages', () => {
  it('an invitation greets the person and sets the password', async () => {
    renderWithProviders(<SetPasswordPage appName="Kanban" />, { me: null, route: '/set-password?token=abc' })
    expect(await screen.findByRole('heading', { name: 'Welcome, Clara Berg' })).toBeTruthy()
    expect(screen.getByText('Choose a password for clara@acme.test. You\'ll be signed in right away.')).toBeTruthy()
    fireEvent.change(screen.getByLabelText(/^New password/), { target: { value: 'secret-pass-1' } })
    fireEvent.change(screen.getByLabelText('Repeat password'), { target: { value: 'other-pass-1' } })
    fireEvent.click(screen.getByRole('button', { name: 'Choose a password' }))
    expect(await screen.findByText('The passwords do not match.')).toBeTruthy()
    fireEvent.change(screen.getByLabelText('Repeat password'), { target: { value: 'secret-pass-1' } })
    fireEvent.click(screen.getByRole('button', { name: 'Choose a password' }))
    const reset = () => f.calls.find((c) => c.url === '/api/auth/password/reset')
    await waitFor(() => expect(reset()).toBeTruthy())
    expect(JSON.parse(String(reset()!.init?.body))).toEqual({ token: 'abc', password: 'secret-pass-1' })
  })

  it('an invalid link offers a new one', async () => {
    renderWithProviders(<SetPasswordPage appName="Kanban" />, { me: null, route: '/set-password?token=nope' })
    expect(await screen.findByText('This link is invalid or has expired.')).toBeTruthy()
  })

  it('"forgot password" answers the same for every address', async () => {
    renderWithProviders(<ForgotPassword onBack={() => {}} />, { me: null })
    fireEvent.change(screen.getByLabelText('Email address'), { target: { value: 'who@example.com' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send link' }))
    expect(await screen.findByText(/If there is an account for who@example.com/)).toBeTruthy()
  })
})
