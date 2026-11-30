// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { qk, type Me } from '../../api'
import { deviceLang } from '../../i18n'
import { me, user } from '../../test/fixtures'
import { mockFetch, renderWithProviders, testQueryClient } from '../../test/render'
import { LangSwitch } from './LangSwitch'

afterEach(() => {
  vi.unstubAllGlobals()
  localStorage.clear()
})

describe('LangSwitch', () => {
  it('signed out: remembers the choice on this device', async () => {
    renderWithProviders(<LangSwitch signedIn={false} />, { lang: 'en' })
    await userEvent.setup().click(screen.getByRole('radio', { name: 'DE' }))
    expect(localStorage.getItem('kanban.lang')).toBe('de')
    expect(deviceLang()).toBe('de')
  })

  it('signed in: saves the profile language and updates the cached user at once', async () => {
    const f = mockFetch({ 'PATCH /api/me': user({ lang: 'de' }) })
    vi.stubGlobal('fetch', f.fn)
    const client = testQueryClient()
    client.setQueryData<Me>(qk.me, me({ user: user({ lang: 'en' }) }))
    renderWithProviders(<LangSwitch signedIn />, { lang: 'en', client })
    expect(screen.getByRole('radio', { name: 'EN' }).getAttribute('aria-checked')).toBe('true')
    await userEvent.setup().click(screen.getByRole('radio', { name: 'DE' }))
    expect(client.getQueryData<Me>(qk.me)?.user.lang).toBe('de')
    await vi.waitFor(() => expect(f.calls.some((c) => c.method === 'PATCH' && c.url.endsWith('/api/me'))).toBe(true))
  })
})
