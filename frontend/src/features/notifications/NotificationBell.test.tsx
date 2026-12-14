// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mockFetch, renderWithProviders } from '../../test/render'
import type { NotificationItem, NotificationList } from './api'
import NotificationBell from './NotificationBell'

const now = new Date()
const yesterday = new Date(now.getTime() - 2 * 86_400_000)

const item = (p: Partial<NotificationItem>): NotificationItem => ({
  id: 1, kind: 'assigned', issue_key: 'WEB-1', issue_title: 'Fix login', project_key: 'WEB', actor_id: 2, actor_name: 'Ben',
  detail: '', read: false, created_at: now.toISOString(), ...p,
})

const LIST: NotificationList = {
  unread: 2,
  has_more: false,
  items: [
    item({ id: 1, kind: 'assigned', issue_key: 'WEB-1' }),
    item({ id: 2, kind: 'mention', issue_key: 'WEB-2', issue_title: 'Docs', detail: 'hey @anna **look**' }),
    item({ id: 3, kind: 'something_new', issue_key: 'WEB-3', read: true, actor_id: null, actor_name: '', created_at: yesterday.toISOString() }),
  ],
}

let fetchMock: ReturnType<typeof mockFetch>

beforeEach(() => {
  fetchMock = mockFetch({
    'GET /api/notifications?limit=1&unread=1': { ...LIST, items: LIST.items.slice(0, 1) },
    'GET /api/notifications?limit=30': LIST,
    'POST /api/notifications/read': { unread: 0 },
  })
  vi.stubGlobal('fetch', fetchMock.fn)
})
afterEach(() => vi.unstubAllGlobals())

describe('NotificationBell', () => {
  it('shows the unread count and lists notifications grouped by day', async () => {
    const user = userEvent.setup()
    renderWithProviders(<NotificationBell />)
    const bell = await screen.findByRole('button', { name: 'Open notifications (2 unread)' })
    expect(bell.textContent).toBe('2')

    await user.click(bell)
    const pop = screen.getByRole('dialog', { name: 'Notifications' })
    await within(pop).findByText('Today')
    expect(within(pop).getByText('Earlier')).toBeTruthy()
    const rows = [...pop.querySelectorAll('.notif-row')].map((r) => r.querySelector('.notif-text')?.textContent)
    expect(rows).toEqual(['Ben assigned WEB-1 to you', 'Ben mentioned you in WEB-2', 'Someone updated WEB-3'])
    // the comment preview is plain text
    expect(pop.querySelector('.notif-quote')?.textContent).toBe('hey @anna look')
    expect(pop.querySelectorAll('.notif-row.unread')).toHaveLength(2)
  })
  it('"mark all as read" posts to the API and Escape closes the popover', async () => {
    const user = userEvent.setup()
    renderWithProviders(<NotificationBell />)
    await user.click(await screen.findByRole('button', { name: /Open notifications/ }))
    await screen.findByText('Today')
    await user.click(screen.getByRole('button', { name: 'Mark all as read' }))
    await waitFor(() => expect(fetchMock.calls.some((c) => c.method === 'POST')).toBe(true))
    const post = fetchMock.calls.find((c) => c.method === 'POST')
    expect(post?.init?.body).toBe('{"all":true}')

    await user.keyboard('{Escape}')
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('⌘/Ctrl-click opens a notification’s issue in a new tab, marks it read and keeps the list open', async () => {
    const win = vi.fn()
    vi.stubGlobal('open', win)
    const user = userEvent.setup()
    renderWithProviders(<NotificationBell />)
    await user.click(await screen.findByRole('button', { name: /Open notifications/ }))
    const row = (await screen.findByText('Docs')).closest('button')!
    await user.keyboard('{Meta>}')
    await user.click(row)
    await user.keyboard('{/Meta}')
    expect(win).toHaveBeenCalledWith('/i/WEB-2?full=1', '_blank', 'noopener')
    await waitFor(() => expect(fetchMock.calls.find((c) => c.method === 'POST')?.init?.body).toBe('{"ids":[2]}'))
    expect(screen.getByRole('dialog', { name: 'Notifications' })).toBeTruthy()
  })
})
