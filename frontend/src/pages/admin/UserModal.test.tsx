// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DialogHost } from '../../components/Dialog'
import { project, user as userFixture } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import { UserModal } from './UserModal'

let fetchMock: ReturnType<typeof mockFetch>
beforeEach(() => {
  fetchMock = mockFetch({
    'GET /api/projects': [project()],
    'GET /api/users/2/projects': [],
    'DELETE /api/users/2': { ok: true },
  })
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
