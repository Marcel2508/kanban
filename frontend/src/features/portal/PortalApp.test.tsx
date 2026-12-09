// @vitest-environment jsdom
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { me, user } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import type { Ticket, TicketSummary } from './api'
import PortalApp from './PortalApp'

const customer = me({ user: user({ id: 50, name: 'Clara Berg', customer_id: 7, customer_name: 'Acme' }), projects: [] })
const summary: TicketSummary = {
  key: 'SUP-1', project_key: 'SUP', project_name: 'Support', title: 'PDF download fails', status: 'Waiting for you', done: false, waiting: true,
  priority: 'high', reporter: 'Clara Berg', created_at: '2026-12-01T10:00:00Z', updated_at: '2026-12-02T10:00:00Z',
}
const ticket: Ticket = {
  ...summary, description: 'Blank page, see ![shot](/api/attachments/12?inline=1)', can_reply: true, files: [],
  replies: [{ id: 3, author: 'Anna', from_team: true, body: 'Which browser?', created_at: '2026-12-01T11:00:00Z', edited: false }],
}

let f: ReturnType<typeof mockFetch>
beforeEach(() => {
  f = mockFetch({
    'GET /api/portal/projects': [{ key: 'SUP', name: 'Support' }],
    'GET /api/portal/tickets?state=open': [summary],
    'GET /api/portal/tickets/SUP-1': ticket,
    'POST /api/portal/tickets/SUP-1/comments': () => ({ ...ticket, waiting: false, status: 'In progress', replies: [...ticket.replies, { id: 4, author: 'Clara Berg', from_team: false, body: 'Firefox', created_at: '2026-12-02T09:00:00Z', edited: false }] }),
    'POST /api/portal/projects/SUP/tickets': () => ({ ...ticket, key: 'SUP-2', title: 'New one', replies: [] }),
    'GET /api/portal/tickets/SUP-2': { ...ticket, key: 'SUP-2', title: 'New one', replies: [] },
  })
  vi.stubGlobal('fetch', f.fn)
})
afterEach(() => vi.unstubAllGlobals())

describe('customer portal', () => {
  it('lists the open tickets of the customer', async () => {
    renderWithProviders(<PortalApp />, { me: customer, route: '/portal' })
    const row = await screen.findByRole('link', { name: /PDF download fails/ })
    expect(row.getAttribute('href')).toBe('/portal/t/SUP-1')
    expect(row.textContent).toContain('Waiting for you')
    expect(screen.getByText(/Clara Berg/)).toBeTruthy()
  })

  it('shows a ticket with the team\'s replies; images go through the portal download', async () => {
    renderWithProviders(<PortalApp />, { me: customer, route: '/portal/t/SUP-1' })
    expect(await screen.findByRole('heading', { name: 'PDF download fails' })).toBeTruthy()
    expect(screen.getAllByText('Waiting for your reply').length).toBeGreaterThan(0)
    expect(screen.getByText('Which browser?')).toBeTruthy()
    expect(screen.getByText('Team')).toBeTruthy()
    expect((screen.getByRole('img', { name: 'shot' }) as HTMLImageElement).getAttribute('src')).toBe('/api/portal/attachments/12?inline=1')
  })

  it('"Problem solved" asks for an optional reason, which goes along', async () => {
    f = mockFetch({
      'GET /api/portal/projects': [{ key: 'SUP', name: 'Support' }],
      'GET /api/portal/tickets/SUP-1': ticket,
      'POST /api/portal/tickets/SUP-1/close': { ...ticket, done: true, waiting: false, status: 'Done' },
    })
    vi.stubGlobal('fetch', f.fn)
    renderWithProviders(<PortalApp />, { me: customer, route: '/portal/t/SUP-1' })
    fireEvent.click(await screen.findByRole('button', { name: 'Problem solved' }))
    fireEvent.change(screen.getByLabelText('Reason (optional)'), { target: { value: 'Works in Chrome' } })
    fireEvent.click(screen.getAllByRole('button', { name: 'Problem solved' }).at(-1)!)
    await waitFor(() => expect(f.calls.some((c) => c.url.endsWith('/close'))).toBe(true))
    expect(JSON.parse(String(f.calls.find((c) => c.url.endsWith('/close'))!.init?.body))).toEqual({ reason: 'Works in Chrome' })
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Problem solved' })).toBeNull())
  })

  it('replies to the ticket', async () => {
    renderWithProviders(<PortalApp />, { me: customer, route: '/portal/t/SUP-1' })
    const box = await screen.findByRole('textbox', { name: 'Reply' })
    fireEvent.change(box, { target: { value: 'Firefox' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send' }))
    await waitFor(() => expect(screen.getByText('Firefox')).toBeTruthy())
    const call = f.calls.find((c) => c.method === 'POST')!
    expect(JSON.parse(String(call.init?.body))).toEqual({ body: 'Firefox' })
    expect(screen.queryByText('Waiting for your reply')).toBeNull()
  })

  it('opens a new ticket with subject, description and urgency', async () => {
    renderWithProviders(<PortalApp />, { me: customer, route: '/portal/new' })
    fireEvent.change(await screen.findByRole('textbox', { name: 'Subject' }), { target: { value: 'New one' } })
    fireEvent.change(screen.getByRole('textbox', { name: 'Description' }), { target: { value: 'Details' } })
    await waitFor(() => expect((screen.getByRole('button', { name: 'Open ticket' }) as HTMLButtonElement).disabled).toBe(false))
    fireEvent.click(screen.getByRole('button', { name: 'Open ticket' }))
    expect(await screen.findByRole('heading', { name: 'New one' })).toBeTruthy()
    const call = f.calls.find((c) => c.method === 'POST')!
    expect(JSON.parse(String(call.init?.body))).toEqual({ title: 'New one', description: 'Details', priority: 'medium' })
  })

  it('any other address leads to the ticket list', async () => {
    renderWithProviders(<PortalApp />, { me: customer, route: '/p/SUP/board' })
    expect(await screen.findByRole('heading', { name: 'Your tickets' })).toBeTruthy()
  })
})

describe('the team preview', () => {
  it('keeps the team download links (the portal ones are for customer accounts)', async () => {
    const { TicketView } = await import('./TicketView')
    renderWithProviders(<TicketView ticket={{ ...ticket, files: [{ id: 5, filename: 'log.txt', mime: 'text/plain', size: 3, author: 'Clara', created_at: '2026-12-01T10:00:00Z' }] }} mode="preview" />)
    expect((screen.getByRole('img', { name: 'shot' }) as HTMLImageElement).getAttribute('src')).toBe('/api/attachments/12?inline=1')
    expect(screen.getByRole('link', { name: 'log.txt' }).getAttribute('href')).toBe('/api/attachments/5')
  })
})
