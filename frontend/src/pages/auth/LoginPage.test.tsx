// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { mockFetch, renderWithProviders } from '../../test/render'
import LoginPage from './LoginPage'

afterEach(() => vi.unstubAllGlobals())

describe('LoginPage', () => {
  it('offers "Forgot password?" only when e-mail is set up', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'GET /api/auth/oidc/config': { enabled: false, password_login: true, password_reset: true } }).fn)
    const { unmount } = renderWithProviders(<LoginPage appName="Kanban" />, { me: null })
    expect(await screen.findByRole('button', { name: 'Forgot password?' })).toBeTruthy()
    unmount()

    // the SSO button shows once the configuration is there
    vi.stubGlobal('fetch', mockFetch({ 'GET /api/auth/oidc/config': { enabled: true, display_name: 'Keycloak', password_login: true, password_reset: false } }).fn)
    renderWithProviders(<LoginPage appName="Kanban" />, { me: null })
    expect(await screen.findByText(/Keycloak/)).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Forgot password?' })).toBeNull()
  })
})
