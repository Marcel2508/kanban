// @vitest-environment jsdom
import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { issue, issueDetail, projectData, sprint } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import { Toaster } from '../../components/ui'
import { dragOver, dropOnto } from '../../test/panelDrop'
import { endPanelDrag } from '../panel-drop/panelDrop'
import IssueLinks from './IssueLinks'

const epic = issue({ id: 1, title: 'Epic' })
const open = issue({ id: 2, title: 'Open child' })
// finished child in a closed sprint: not part of the default issue list
const finished = issue({ id: 3, title: 'Finished child', lane_id: 3, sprint_id: 9 })
const link = (id: number, target: number) => ({ id, type: 'relates', source_id: target, target_id: 1, source_key: `WEB-${target}`, target_key: 'WEB-1', created_at: '' })

const foreign = {
  id: 3, type: 'blocks', source_id: 77, target_id: 1, source_key: 'OPS-7', target_key: 'WEB-1', created_at: '',
  foreign: { id: 77, key: 'OPS-7', project_key: 'OPS', project_name: 'Operations', title: 'Server upgrade', status: 'Doing', status_tone: 'active', done: false },
}
// an open blocker in a project the user cannot see
const hidden = { id: 4, type: 'blocks', source_id: 0, target_id: 1, source_key: 'SEC-2', target_key: 'WEB-1', created_at: '', foreign: { hidden: true, key: 'SEC-2', done: false } }
let calls: ReturnType<typeof mockFetch>['calls']

beforeEach(() => {
  const f = mockFetch({
    'GET /api/projects': [{ id: 1, key: 'WEB', name: 'Website', role: 'member' }, { id: 2, key: 'OPS', name: 'Operations', role: 'viewer' }],
    'GET /api/projects/OPS/issues?include_closed=1': [issue({ id: 78, key: 'OPS-8', title: 'Backup job' })],
    'POST /api/issues/WEB-1/links': { id: 9 },
    'GET /api/projects/WEB/links': [link(1, 2), link(2, 3), foreign, hidden],
    'DELETE /api/links/4': { ok: true },
    'GET /api/projects/WEB/issues': [epic, open],
    'GET /api/projects/WEB/issues?include_closed=1': [epic, open, finished],
  })
  calls = f.calls
  vi.stubGlobal('fetch', f.fn)
})
afterEach(() => vi.unstubAllGlobals())

describe('IssueLinks', () => {
  it('shows title and status of linked issues from closed sprints', async () => {
    const data = projectData({ sprints: [sprint({ id: 9, state: 'closed' })] })
    renderWithProviders(<IssueLinks issue={issueDetail({ id: 1 })} data={data} canEdit={false} />)
    expect(await screen.findByText('Finished child')).toBeTruthy()
    expect(screen.getByText('Open child')).toBeTruthy()
    const row = screen.getByText('Finished child').closest('.link-row')
    expect(row?.textContent).toContain('Done')
  })

  it('shows issues of other projects with their own status and links to them', async () => {
    const user = userEvent.setup()
    renderWithProviders(<IssueLinks issue={issueDetail({ id: 1 })} data={projectData()} canEdit />)
    const row = (await screen.findByText('Server upgrade')).closest('.link-row') as HTMLElement
    expect(row.textContent).toContain('OPS-7')
    expect(row.textContent).toContain('Operations')
    expect(row.textContent).toContain('Doing')
    expect(within(row).getByRole('link').getAttribute('href')).toBe('/i/OPS-7?full=1')
    expect(screen.getByRole('status').textContent).toContain('Blocked by OPS-7, SEC-2') // banner, also with the issue without access
    // an issue without access: its key, no title or link, but it can be removed
    const hiddenRow = screen.getByText('No access').closest('.link-row') as HTMLElement
    expect(within(hiddenRow).queryByRole('link')).toBeNull()
    expect(hiddenRow.textContent).toContain('SEC-2')
    expect(hiddenRow.textContent).toContain('open')
    await user.click(within(hiddenRow).getByRole('button', { name: 'Remove link' }))
    await waitFor(() => expect(calls.some((c) => c.method === 'DELETE' && c.url === '/api/links/4')).toBe(true))

    // one search over the issues of all projects: this project's first, others with their project's name
    await user.click(screen.getByRole('button', { name: /^Link$/ }))
    await user.click(screen.getByRole('button', { name: 'Choose issue …' }))
    await screen.findByRole('option', { name: /OPS-8/ })
    const options = screen.getAllByRole('option').map((o) => o.textContent ?? '')
    expect(options[0]).toMatch(/^WEB-/)
    expect(options.at(-1)).toContain('Operations')
    await user.type(screen.getByPlaceholderText('Search key or title (all projects) …'), 'OPS')
    await user.click(await screen.findByRole('option', { name: /OPS-8 · Backup job/ }))
    await waitFor(() => expect(calls.some((c) => c.method === 'POST')).toBe(true))
    const post = calls.find((c) => c.method === 'POST')
    expect(post?.url).toBe('/api/issues/WEB-1/links')
    expect(JSON.parse(String(post?.init?.body))).toEqual({ target_key: 'OPS-8', type: 'relates' })
    // the other project's lists (and its links) are refreshed too
    await waitFor(() => expect(calls.filter((c) => c.url === '/api/projects/OPS/issues?include_closed=1').length).toBeGreaterThan(1))
  })

  it('shows a finished issue without access as done, and no remove button for readers', async () => {
    vi.stubGlobal('fetch', mockFetch({
      'GET /api/projects': [{ id: 1, key: 'WEB', name: 'Website', role: 'viewer' }],
      'GET /api/projects/WEB/links': [{ ...hidden, foreign: { hidden: true, key: 'SEC-2', done: true } }],
      'GET /api/projects/WEB/issues?include_closed=1': [epic],
    }).fn)
    renderWithProviders(<IssueLinks issue={issueDetail({ id: 1 })} data={projectData()} canEdit={false} />)
    const row = (await screen.findByText('No access')).closest('.link-row') as HTMLElement
    expect(row.textContent).toContain('done')
    expect(within(row).queryByRole('button')).toBeNull()
    expect(screen.queryByRole('status')).toBeNull() // a finished blocker no longer blocks
  })

  describe('dropping a card', () => {
    afterEach(() => { act(() => { endPanelDrag(false) }) })
    const render = () => renderWithProviders(<><aside className="panel"><IssueLinks issue={issueDetail({ id: 1, key: 'WEB-1' })} data={projectData()} canEdit /></aside><Toaster /></>)
    const group = (label: string) => screen.getByText(label, { selector: '.links-group-label' }).closest<HTMLElement>('.links-group')!
    const posted = () => calls.filter((c) => c.method === 'POST').map((c) => JSON.parse(String(c.init?.body)))

    it('on a group links with that group’s type', async () => {
      render()
      await screen.findByText('Blocked by')
      dropOnto(group('Blocked by'), issue({ id: 5, key: 'WEB-5' }))
      await waitFor(() => expect(posted()).toEqual([{ target_key: 'WEB-5', type: 'blocked_by' }]))
      expect(await screen.findByText('WEB-1 is now blocked by WEB-5')).toBeTruthy()
    })

    it('beside the groups links as "relates", and that group lights up while it is there', async () => {
      const { container } = render()
      await screen.findByText('Relates to')
      const section = container.querySelector<HTMLElement>('.drop-zone')!
      dragOver(section, issue({ id: 5, key: 'WEB-5' }))
      expect(section.className).toContain('drop-over')
      expect(group('Relates to').className).toContain('drop-over') // where it will land
      expect(group('Blocked by').className).not.toContain('drop-over')
      act(() => { endPanelDrag(true) })
      await waitFor(() => expect(posted()).toEqual([{ target_key: 'WEB-5', type: 'relates' }]))
      expect(await screen.findByText('WEB-1 and WEB-5 are now linked')).toBeTruthy()
    })

    it('refuses an issue that is linked already', async () => {
      const { container } = render()
      await screen.findByText('Relates to')
      const section = container.querySelector<HTMLElement>('.drop-zone')!
      dragOver(section, issue({ id: 2, key: 'WEB-2' }))
      expect(section.className).not.toMatch(/drop-(ok|over)/)
      act(() => { endPanelDrag(true) })
      expect(posted()).toEqual([])
    })
  })
})
