// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DialogHost } from '../../components/Dialog'
import { project, user as userFixture } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import { UserModal } from './UserModal'

let fetchMock: ReturnType<typeof mockFetch>
let routes: Parameters<typeof mockFetch>[0]
beforeEach(() => {
  routes = {
    'GET /api/projects': [project()],
    'GET /api/users/2/projects': [],
    'DELETE /api/users/2': { ok: true },
  }
  fetchMock = mockFetch(routes)
  vi.stubGlobal('fetch', fetchMock.fn)
})
afterEach(() => vi.unstubAllGlobals())

const ben = userFixture({ id: 2, username: 'ben', name: 'Ben Berger', email: 'ben@example.com', is_admin: false })

describe('UserModal delete', () => {
  it('deletes another user after confirmation and closes', async () => {
    const u = userEvent.setup()
    const onClose = vi.fn()
    renderWithProviders(<><UserModal user={ben} onClose={onClose} /><DialogHost /></>)
    await u.click(screen.getByRole('button', { name: 'Delete user' }))
    const dialog = screen.getByRole('alertdialog', { name: 'Delete Ben Berger?' })
    expect(dialog.textContent).toContain('cannot be undone')
    await u.click(within(dialog).getByRole('button', { name: 'Delete user' }))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(fetchMock.calls.some((c) => c.method === 'DELETE' && c.url === '/api/users/2')).toBe(true)
  })

  it('does nothing when the confirmation is cancelled', async () => {
    const u = userEvent.setup()
    const onClose = vi.fn()
    renderWithProviders(<><UserModal user={ben} onClose={onClose} /><DialogHost /></>)
    await u.click(screen.getByRole('button', { name: 'Delete user' }))
    await u.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Cancel' }))
    expect(fetchMock.calls.some((c) => c.method === 'DELETE')).toBe(false)
    expect(onClose).not.toHaveBeenCalled()
  })

  it('offers no delete for your own account or when creating', () => {
    const { unmount } = renderWithProviders(<UserModal user={userFixture()} onClose={() => {}} />)
    expect(screen.queryByRole('button', { name: 'Delete user' })).toBeNull()
    unmount()
    renderWithProviders(<UserModal user={null} onClose={() => {}} />)
    expect(screen.queryByRole('button', { name: 'Delete user' })).toBeNull()
  })
})

const bodyOf = (method: string, url: string) => {
  const call = fetchMock.calls.find((c) => c.method === method && c.url === url)
  return call ? JSON.parse(String(call.init?.body ?? '{}')) : undefined
}

async function fillNewUser(u: ReturnType<typeof userEvent.setup>) {
  await u.type(screen.getByLabelText('Name'), 'Nina Neu')
  await u.type(screen.getByLabelText('Username'), 'nina')
  await u.type(screen.getByLabelText('Email'), 'nina@example.com')
}

describe('UserModal sign-in', () => {
  it('invites a new user by default and shows the link to pass on', async () => {
    routes['POST /api/users'] = (init?: RequestInit) => ({ ...userFixture({ id: 9, name: 'Nina Neu', email: 'nina@example.com', is_admin: false }), ...JSON.parse(String(init?.body)), invited: true, invite_url: 'https://kanban.test/set-password?token=t1', mailed: false })
    const u = userEvent.setup()
    const onClose = vi.fn()
    renderWithProviders(<UserModal user={null} onClose={onClose} />)
    await fillNewUser(u)
    expect(screen.queryByLabelText(/^Password/)).toBeNull()
    await u.click(screen.getByRole('button', { name: 'Create' }))
    expect(await screen.findByText('Email is not set up. Send Nina Neu this link:')).toBeTruthy()
    expect(screen.getByText('https://kanban.test/set-password?token=t1')).toBeTruthy()
    const body = bodyOf('POST', '/api/users')
    expect(body.access).toBe('invite')
    expect(body.password).toBeUndefined()
    expect(onClose).not.toHaveBeenCalled()
    await u.click(screen.getByRole('button', { name: 'Close' }))
    expect(onClose).toHaveBeenCalled()
  })

  it('sets a password that is shown on request and has to be changed at the first sign-in', async () => {
    routes['POST /api/users'] = userFixture({ id: 9 })
    const u = userEvent.setup()
    const onClose = vi.fn()
    renderWithProviders(<UserModal user={null} onClose={onClose} />)
    await fillNewUser(u)
    await u.click(screen.getByRole('button', { name: 'Set password' }))
    const pw = screen.getByLabelText(/^Password/) as HTMLInputElement
    await u.type(pw, 'temporary-1')
    expect(pw.type).toBe('password')
    await u.click(screen.getByRole('button', { name: 'Show password' }))
    expect(pw.type).toBe('text')
    expect((screen.getByRole('checkbox', { name: 'Change at next sign-in' }) as HTMLInputElement).checked).toBe(true)
    await u.click(screen.getByRole('button', { name: 'Create' }))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(bodyOf('POST', '/api/users')).toMatchObject({ access: 'password', password: 'temporary-1', must_change_password: true })
  })

  it('offers only single sign-on while password sign-in is limited to admins', async () => {
    routes['GET /api/auth/oidc/config'] = { enabled: true, password_login: false, link_by_email: true, display_name: 'Keycloak' }
    routes['POST /api/users'] = userFixture({ id: 9 })
    const u = userEvent.setup()
    renderWithProviders(<UserModal user={null} onClose={() => {}} />)
    expect(await screen.findByText('They sign in with single sign-on using this email address.')).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Send invitation' })).toBeNull()
    await u.click(screen.getByRole('checkbox', { name: 'Administrator' }))
    expect(screen.getByRole('button', { name: 'Send invitation' })).toBeTruthy()
    await u.click(screen.getByRole('checkbox', { name: 'Administrator' }))
    await fillNewUser(u)
    await u.click(screen.getByRole('button', { name: 'Create' }))
    await waitFor(() => expect(bodyOf('POST', '/api/users')?.access).toBe('sso'))
  })

  it('sends an invited user a new link', async () => {
    routes['POST /api/users/2/invite'] = { id: 2, name: 'Ben Berger', email: 'ben@example.com', is_active: true, pending: true, invite_url: 'https://kanban.test/set-password?token=t2', mailed: true }
    const u = userEvent.setup()
    renderWithProviders(<UserModal user={{ ...ben, has_password: false, invited: true }} onClose={() => {}} />)
    expect(screen.getByText('Invited')).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Send reset link' })).toBeNull()
    await u.click(screen.getByRole('button', { name: 'Send the invitation again' }))
    expect(await screen.findByText("The email to ben@example.com is on its way. If it doesn't arrive, send this link yourself:")).toBeTruthy()
    expect(screen.getByText('https://kanban.test/set-password?token=t2')).toBeTruthy()
  })

  it('creates a reset link, and flags a new password to be changed', async () => {
    routes['POST /api/users/2/password-reset'] = { url: 'https://kanban.test/set-password?token=t3', mailed: false }
    routes['PATCH /api/users/2'] = ben
    const u = userEvent.setup()
    const onClose = vi.fn()
    renderWithProviders(<UserModal user={{ ...ben, has_password: true }} onClose={onClose} />)
    await u.click(screen.getByRole('button', { name: 'Send reset link' }))
    expect(await screen.findByText('https://kanban.test/set-password?token=t3')).toBeTruthy()
    await u.keyboard('{Escape}') // closes the link only, not the edit dialog under it
    await waitFor(() => expect(screen.queryByText('https://kanban.test/set-password?token=t3')).toBeNull())
    expect(screen.getByRole('button', { name: 'Send reset link' })).toBeTruthy()
    expect(onClose).not.toHaveBeenCalled()
    expect(screen.queryByRole('checkbox', { name: 'Change at next sign-in' })).toBeNull()
    await u.type(screen.getByLabelText(/^New password/), 'temporary-2')
    expect((screen.getByRole('checkbox', { name: 'Change at next sign-in' }) as HTMLInputElement).checked).toBe(true)
    await u.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(bodyOf('PATCH', '/api/users/2')).toMatchObject({ password: 'temporary-2', must_change_password: true })
  })
})

describe('UserModal links', () => {
  it('invites an imported account without password, and offers nothing for deactivated or SSO accounts', async () => {
    routes['POST /api/users/2/invite'] = { id: 2, name: 'Ben Berger', email: 'ben@example.com', is_active: true, pending: true, invite_url: 'https://kanban.test/set-password?token=t4', mailed: false }
    const u = userEvent.setup()
    const { unmount } = renderWithProviders(<UserModal user={{ ...ben, has_password: false }} onClose={() => {}} />)
    await u.click(screen.getByRole('button', { name: 'Send invitation' }))
    expect(await screen.findByText('https://kanban.test/set-password?token=t4')).toBeTruthy()
    unmount()
    for (const variant of [{ has_password: true, is_active: false }, { has_password: false, invited: true, is_active: false }, { has_password: false, sso_only: true }]) {
      const r = renderWithProviders(<UserModal user={{ ...ben, ...variant }} onClose={() => {}} />)
      for (const name of ['Send reset link', 'Send the invitation again', 'Send invitation']) expect(screen.queryByRole('button', { name })).toBeNull()
      r.unmount()
    }
  })

  it('never saves a password whose field is hidden', async () => {
    routes['GET /api/auth/oidc/config'] = { enabled: true, password_login: false, link_by_email: true, display_name: 'Keycloak' }
    routes['PATCH /api/users/2'] = ben
    const u = userEvent.setup()
    const onClose = vi.fn()
    renderWithProviders(<UserModal user={{ ...ben, has_password: true }} onClose={onClose} />)
    await waitFor(() => expect(screen.queryByLabelText('New password')).toBeNull())
    await u.click(screen.getByRole('checkbox', { name: 'Administrator' }))
    await u.type(screen.getByLabelText('New password'), 'temporary-2')
    await u.click(screen.getByRole('checkbox', { name: 'Administrator' }))
    expect(screen.queryByLabelText('New password')).toBeNull()
    await u.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(bodyOf('PATCH', '/api/users/2').password).toBeUndefined()
  })

  it('hides "Single sign-on only" while SSO does not link by e-mail', async () => {
    routes['GET /api/auth/oidc/config'] = { enabled: true, password_login: true, link_by_email: false, display_name: 'Keycloak' }
    renderWithProviders(<UserModal user={null} onClose={() => {}} />)
    await waitFor(() => expect(fetchMock.calls.some((c) => c.url === '/api/auth/oidc/config')).toBe(true))
    await screen.findByRole('button', { name: 'Send invitation' })
    expect(screen.queryByRole('button', { name: 'Single sign-on only' })).toBeNull()
  })
})
