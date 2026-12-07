// @vitest-environment jsdom
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mockFetch, renderWithProviders } from '../../test/render'
import { ForgotPassword, SetPasswordPage } from './AccountPages'

let f: ReturnType<typeof mockFetch>
beforeEach(() => {
  f = mockFetch({
    'GET /api/auth/password/token?token=abc': { purpose: 'invite', name: 'Clara Berg', email: 'clara@acme.test', customer: 'Acme' },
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
    window.history.replaceState(null, '', '/set-password?token=abc')
    renderWithProviders(<SetPasswordPage appName="Kanban" />, { me: null })
    expect(await screen.findByRole('heading', { name: 'Welcome, Clara Berg' })).toBeTruthy()
    expect(screen.getByText(/customer portal \(Acme\): account clara@acme.test/)).toBeTruthy()
    fireEvent.change(screen.getByLabelText(/^New password/), { target: { value: 'secret-pass-1' } })
    fireEvent.change(screen.getByLabelText('Repeat password'), { target: { value: 'other-pass-1' } })
    fireEvent.click(screen.getByRole('button', { name: 'Choose a password' }))
    expect(await screen.findByText('The passwords do not match.')).toBeTruthy()
    fireEvent.change(screen.getByLabelText('Repeat password'), { target: { value: 'secret-pass-1' } })
    fireEvent.click(screen.getByRole('button', { name: 'Choose a password' }))
    await waitFor(() => expect(f.calls.some((c) => c.method === 'POST')).toBe(true))
    expect(JSON.parse(String(f.calls.find((c) => c.method === 'POST')!.init?.body))).toEqual({ token: 'abc', password: 'secret-pass-1' })
    await waitFor(() => expect(window.location.search).toBe(''))
  })

  it('an invalid link offers a new one', async () => {
    window.history.replaceState(null, '', '/set-password?token=nope')
    renderWithProviders(<SetPasswordPage appName="Kanban" />, { me: null })
    expect(await screen.findByText('This link is invalid or has expired.')).toBeTruthy()
  })

  it('"forgot password" answers the same for every address', async () => {
    renderWithProviders(<ForgotPassword onBack={() => {}} />, { me: null })
    fireEvent.change(screen.getByLabelText('Email address'), { target: { value: 'who@example.com' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send link' }))
    expect(await screen.findByText(/If there is an account for who@example.com/)).toBeTruthy()
  })
})
