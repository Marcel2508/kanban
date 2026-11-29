// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { qk } from '../../api'
import { project, projectData } from '../../test/fixtures'
import { mockFetch, renderWithProviders, testQueryClient } from '../../test/render'
import { LanesTab } from './LanesTab'

afterEach(() => vi.unstubAllGlobals())

describe('deleting a lane', () => {
  it('asks for a target lane when the server reports issues the list did not show', async () => {
    // e.g. done issues of closed sprints: not in the loaded issue list, but still in the lane
    const f = mockFetch({
      'DELETE /api/lanes/3': () => new Response(JSON.stringify({ error: 'lane_not_empty', message: 'lane has issues; pass move_to' }), { status: 400 }),
      'DELETE /api/lanes/3?move_to=1': { ok: true },
    })
    vi.stubGlobal('fetch', f.fn)
    vi.stubGlobal('confirm', () => true)
    const client = testQueryClient()
    client.setQueryData(qk.issues('WEB'), [])
    const data = projectData({ project: project({ role: 'owner' }) })
    renderWithProviders(<LanesTab data={data} canManage />, { client })
    const user = userEvent.setup()
    await user.click(screen.getAllByRole('button', { name: 'Delete lane' })[data.lanes.length - 1]!)
    expect(await screen.findByText('Move issues in this lane to:')).toBeTruthy()
    await user.click(screen.getByRole('button', { name: 'Delete' }))
    await vi.waitFor(() => expect(f.calls.some((c) => c.method === 'DELETE' && c.url.endsWith('/api/lanes/3?move_to=1'))).toBe(true))
  })
})
