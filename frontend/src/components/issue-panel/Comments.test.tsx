// @vitest-environment jsdom
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { issueDetail } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import { Comments } from './Comments'

let f: ReturnType<typeof mockFetch>
beforeEach(() => {
  f = mockFetch({ 'POST /api/issues/WEB-1/comments': (init: RequestInit | undefined) => ({ id: 9, ...JSON.parse(String(init?.body)) }) })
  vi.stubGlobal('fetch', f.fn)
})
afterEach(() => vi.unstubAllGlobals())

const ticket = issueDetail({
  key: 'WEB-1',
  contacts: [{ id: 50, name: 'Clara', email: 'clara@acme.test', pending: false, is_active: true }],
  comments: [
    { id: 1, user_id: 1, user_name: 'Anna', body: 'internal one', created_at: '2026-12-01T10:00:00Z', updated_at: '2026-12-01T10:00:00Z', visibility: 'internal' },
    { id: 2, user_id: 1, user_name: 'Anna', body: 'to them', created_at: '2026-12-01T11:00:00Z', updated_at: '2026-12-01T11:00:00Z', visibility: 'external' },
    { id: 3, user_id: 50, user_name: 'Clara', body: 'from them', created_at: '2026-12-01T12:00:00Z', updated_at: '2026-12-01T12:00:00Z', visibility: 'external', by_customer: true },
  ],
})
const bodies = () => f.calls.filter((c) => c.method === 'POST').map((c) => JSON.parse(String(c.init?.body)))

describe('comments of a customer ticket', () => {
  it('marks replies to and from the customer', () => {
    renderWithProviders(<Comments issue={ticket} members={[]} canEdit onChange={() => {}} customer="Acme" />)
    expect(screen.getByText('To the customer')).toBeTruthy()
    expect(screen.getByText('From the customer')).toBeTruthy()
    expect(screen.getByText('internal one').closest('.comment')?.className).not.toContain('is-external')
  })

  it('an internal note is the default; a reply to the customer is chosen each time', async () => {
    renderWithProviders(<Comments issue={ticket} members={[]} canEdit onChange={() => {}} customer="Acme" />)
    const box = screen.getByRole('textbox')
    fireEvent.change(box, { target: { value: 'note' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send' }))
    await waitFor(() => expect(bodies()).toEqual([{ body: 'note' }]))
    fireEvent.click(screen.getByRole('button', { name: 'Reply to the customer' }))
    expect(screen.getByText('By email to Clara')).toBeTruthy()
    expect(screen.getByRole('textbox').getAttribute('placeholder')).toBe('Reply to Acme …')
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'hello' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send to Acme' }))
    await waitFor(() => expect(bodies()).toEqual([{ body: 'note' }, { body: 'hello', visibility: 'external' }]))
    // back to an internal note after sending
    await waitFor(() => expect(screen.getByRole('button', { name: 'Internal note' }).getAttribute('aria-pressed')).toBe('true'))
  })

  it('no choice on other issues', () => {
    renderWithProviders(<Comments issue={ticket} members={[]} canEdit onChange={() => {}} />)
    expect(screen.queryByRole('button', { name: 'Reply to the customer' })).toBeNull()
  })
})
