// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { me, project, projectData, user } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import { CustomersTab } from './CustomersTab'

const link = 'https://todo.example.com/set-password?token=abc'
const data = projectData({
  project: project({ key: 'SUP', is_support: true, use_sprints: false }),
  customers: [{
    id: 7, name: 'Acme', created_at: '2026-12-01T00:00:00Z',
    accounts: [{ id: 51, name: 'Tom Kruse', email: 'tom@acme.test', is_active: true, pending: true }],
  }],
})

let f: ReturnType<typeof mockFetch>
beforeEach(() => {
  f = mockFetch({
    'POST /api/customers/7/accounts': (init?: RequestInit) => ({ id: 52, ...JSON.parse(String(init?.body)), is_active: true, pending: true, invite_url: link, mailed: false }),
    'POST /api/users/51/invite': { id: 51, name: 'Tom Kruse', email: 'tom@acme.test', is_active: true, pending: true, invite_url: `${link}2`, mailed: true },
  })
  vi.stubGlobal('fetch', f.fn)
})
afterEach(() => vi.unstubAllGlobals())

const owner = me({ user: user({ is_admin: false }) })

describe('customer invitations', () => {
  it('shows the link to pass on when e-mail is not set up', async () => {
    const u = userEvent.setup()
    renderWithProviders(<CustomersTab data={data} canManage />, { me: owner })
    await u.click(screen.getByRole('button', { name: 'Invite person' }))
    await u.type(screen.getByLabelText('Name'), 'Clara Berg')
    await u.type(screen.getByLabelText('Email'), 'clara@acme.test')
    await u.click(screen.getAllByRole('button', { name: 'Invite person' }).at(-1)!)
    expect(await screen.findByText('Email is not set up. Send Clara Berg this link:')).toBeTruthy()
    expect(screen.getByText(link)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Copy link' })).toBeTruthy()
  })

  it('"Send the invitation again" shows the new link too', async () => {
    const u = userEvent.setup()
    renderWithProviders(<CustomersTab data={data} canManage />, { me: owner })
    await u.click(screen.getByRole('button', { name: 'Send the invitation again' }))
    expect(await screen.findByText(/The email to tom@acme.test is on its way/)).toBeTruthy()
    expect(screen.getByText(`${link}2`)).toBeTruthy()
    await waitFor(() => expect(f.calls.some((c) => c.url === '/api/users/51/invite')).toBe(true))
  })
})
