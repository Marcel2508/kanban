// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { issue, projectData } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import CreateIssueModal from './CreateIssueModal'

let f: ReturnType<typeof mockFetch>
beforeEach(() => {
  f = mockFetch({ 'POST /api/projects/WEB/issues': issue({ key: 'WEB-31' }) })
  vi.stubGlobal('fetch', f.fn)
})
afterEach(() => vi.unstubAllGlobals())

describe('new issue dialog', () => {
  it('sets labels right away', async () => {
    const u = userEvent.setup()
    const data = projectData({ labels: [{ id: 3, project_id: 1, name: 'customer', color: 'red' }, { id: 4, project_id: 1, name: 'backend', color: 'blue' }] })
    renderWithProviders(<CreateIssueModal data={data} onClose={() => {}} />)
    await u.type(screen.getByRole('textbox', { name: 'Title' }), 'Login fails')
    await u.click(screen.getByRole('button', { name: 'Labels' }))
    await u.click(screen.getByRole('option', { name: 'customer' }))
    await u.keyboard('{Escape}')
    await u.click(screen.getByRole('button', { name: /Create issue/ }))
    await waitFor(() => expect(f.calls.some((c) => c.method === 'POST')).toBe(true))
    expect(JSON.parse(String(f.calls.find((c) => c.method === 'POST')!.init?.body))).toMatchObject({ title: 'Login fails', label_ids: [3] })
  })
})
