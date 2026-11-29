// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { qk } from '../../api'
import { issue, project, projectData } from '../../test/fixtures'
import { mockFetch, renderWithProviders, testQueryClient } from '../../test/render'
import { LanesTab } from './LanesTab'

afterEach(() => vi.unstubAllGlobals())

describe('deleting a lane', () => {
  it('asks for a target lane when the server reports issues the list did not show', async () => {
    // e.g. an issue another user added after the list was loaded
    const f = mockFetch({
      'DELETE /api/lanes/3': () => new Response(JSON.stringify({ error: 'lane_not_empty', message: 'lane has issues; pass move_to' }), { status: 400 }),
      'DELETE /api/lanes/3?move_to=1': { ok: true },
    })
    vi.stubGlobal('fetch', f.fn)
    vi.stubGlobal('confirm', () => true)
    const client = testQueryClient()
    client.setQueryData(qk.issuesWithClosed('WEB'), [])
    const data = projectData({ project: project({ role: 'owner' }) })
    renderWithProviders(<LanesTab data={data} canManage />, { client })
    const user = userEvent.setup()
    await user.click(screen.getAllByRole('button', { name: 'Delete lane' })[data.lanes.length - 1]!)
    expect(await screen.findByText('Move issues in this lane to:')).toBeTruthy()
    await user.click(screen.getByRole('button', { name: 'Delete' }))
    await vi.waitFor(() => expect(f.calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/api/lanes/3?move_to=1'))).toBe(true))
  })

  it('counts issues of closed sprints: a lane holding only those asks for a target lane right away', async () => {
    const f = mockFetch({
      // the board's list (without closed sprints) would show this lane as empty
      'GET /api/projects/WEB/issues?include_closed=1': [issue({ id: 9, key: 'WEB-9', lane_id: 3, sprint_id: 4 })],
    })
    vi.stubGlobal('fetch', f.fn)
    const confirm = vi.fn(() => true)
    vi.stubGlobal('confirm', confirm)
    const data = projectData({ project: project({ role: 'owner' }) })
    const { client } = renderWithProviders(<LanesTab data={data} canManage />)
    await vi.waitFor(() => expect(client.getQueryData(qk.issuesWithClosed('WEB'))).toBeTruthy())
    const user = userEvent.setup()
    await user.click(screen.getAllByRole('button', { name: 'Delete lane' })[data.lanes.length - 1]!)
    expect(await screen.findByText('Move issues in this lane to:')).toBeTruthy()
    expect(confirm).not.toHaveBeenCalled()
    expect(f.calls.some((c) => c.method === 'DELETE')).toBe(false)
  })
})
