// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { mockFetch, renderWithProviders } from '../../test/render'
import { GeneralSettingsView, SsoSettingsView } from './AdminSettings'
import type { GeneralSettings, SsoSettings } from './api'

afterEach(() => vi.unstubAllGlobals())

const general = (p: Partial<GeneralSettings> = {}): GeneralSettings => ({
  app_url: 'https://kanban.example.com', app_url_source: 'settings', extra_urls: [],
  max_upload_mb: 25, max_upload_source: 'default', max_upload_limit: 1024, ...p,
})

describe('admin settings: public addresses', () => {
  it('adds the current address as a further one and saves the list', async () => {
    const user = userEvent.setup()
    const f = mockFetch({
      'GET /api/admin/settings/general': general({ extra_urls: ['https://support.example.org'] }),
      'PUT /api/admin/settings/general': (init: RequestInit | undefined) => general(JSON.parse(String(init!.body))),
    })
    vi.stubGlobal('fetch', f.fn)
    renderWithProviders(<GeneralSettingsView />)
    const list = (await screen.findByRole('textbox', { name: 'Further addresses' })) as HTMLTextAreaElement
    expect(list.value).toBe('https://support.example.org')
    // jsdom runs on http://localhost:3000, which is not listed
    await user.click(screen.getByRole('button', { name: 'Add as further address' }))
    expect(list.value).toBe(`https://support.example.org\n${window.location.origin}`)
    expect(screen.queryByRole('button', { name: 'Add as further address' })).toBeNull()
    await user.type(list, '\n\n  https://intern.example.net  ')
    await user.click(screen.getByRole('button', { name: /Save/ }))
    await waitFor(() => expect(f.calls.some((c) => c.method === 'PUT')).toBe(true))
    const body = JSON.parse(String(f.calls.find((c) => c.method === 'PUT')!.init!.body))
    expect(body.extra_urls).toEqual(['https://support.example.org', window.location.origin, 'https://intern.example.net'])
  })

  it('takes the current address over as the main one', async () => {
    const user = userEvent.setup()
    const f = mockFetch({
      'GET /api/admin/settings/general': general({ extra_urls: ['https://support.example.org'] }),
      'PUT /api/admin/settings/general': (init: RequestInit | undefined) => general(JSON.parse(String(init!.body))),
    })
    vi.stubGlobal('fetch', f.fn)
    renderWithProviders(<GeneralSettingsView />)
    await user.click(await screen.findByRole('button', { name: 'Use as main address' }))
    expect((screen.getByRole('textbox', { name: 'Public address' }) as HTMLInputElement).value).toBe(window.location.origin)
    expect(screen.queryByText(/which is not listed/)).toBeNull()
    await user.click(screen.getByRole('button', { name: /Save/ }))
    await waitFor(() => expect(f.calls.some((c) => c.method === 'PUT')).toBe(true))
    const body = JSON.parse(String(f.calls.find((c) => c.method === 'PUT')!.init!.body))
    expect(body).toMatchObject({ app_url: window.location.origin, extra_urls: ['https://support.example.org'] })
  })

  it('shows no note on a listed address', async () => {
    vi.stubGlobal('fetch', mockFetch({
      'GET /api/admin/settings/general': general({ extra_urls: [window.location.origin.toUpperCase() + '/'] }),
    }).fn)
    renderWithProviders(<GeneralSettingsView />)
    await screen.findByRole('textbox', { name: 'Further addresses' })
    expect(screen.queryByText(/which is not listed/)).toBeNull()
  })

  it('lists the SSO redirect URI of every address', async () => {
    const sso = (uris: string[]): Partial<SsoSettings> => ({
      source: 'settings', active: false, enabled: false, issuer: '', client_id: '', client_secret_set: false, display_name: '',
      scopes: 'openid email profile', auto_create: true, link_by_email: true, trust_email: false, allowed_domains: '',
      admin_group: '', groups_claim: 'groups', password_login: true, redirect_uri: uris[0], redirect_uris: uris,
    })
    const cb = (o: string) => `${o}/api/auth/oidc/callback`
    vi.stubGlobal('fetch', mockFetch({ 'GET /api/admin/settings/sso': sso([cb('https://kanban.example.com'), cb('https://support.example.org')]) }).fn)
    const { unmount } = renderWithProviders(<SsoSettingsView />)
    expect(await screen.findByText(cb('https://support.example.org'))).toBeTruthy()
    expect(screen.getByText(cb('https://kanban.example.com'))).toBeTruthy()
    expect(screen.getByText(/Register all of them/)).toBeTruthy()
    unmount()
    vi.stubGlobal('fetch', mockFetch({ 'GET /api/admin/settings/sso': sso([cb('https://kanban.example.com')]) }).fn)
    renderWithProviders(<SsoSettingsView />)
    expect(await screen.findByText(/Register this as an allowed redirect/)).toBeTruthy()
  })
})
