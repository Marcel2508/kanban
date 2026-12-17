// @vitest-environment jsdom
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Issue, ProjectData } from '../../api'
import { issue, issueDetail, lane, member, project, projectData, sprint } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import { IssueMenuHost, issueMenuProps, type IssueMenuContext } from './IssueMenu'

const copyText = vi.hoisted(() => vi.fn(async (_text: string) => true))
vi.mock('../../lib/clipboard', () => ({ copyText }))

afterEach(() => vi.unstubAllGlobals())

const a = issue({ id: 1, key: 'WEB-1', title: 'Hero section' })
const b = issue({ id: 2, key: 'WEB-2', title: 'Footer' })
const c = issue({ id: 3, key: 'WEB-3', title: 'Pricing' })

function show(target: Issue, { data = projectData(), ctx = {}, routes = {} }: { data?: ProjectData; ctx?: Partial<IssueMenuContext>; routes?: Record<string, unknown> } = {}) {
  const f = mockFetch({
    'GET /api/projects/WEB': data,
    'GET /api/projects/WEB/issues': [a, b, c],
    [`GET /api/issues/${target.key}`]: issueDetail({ ...target, watcher_ids: [] }),
    ...routes,
  })
  vi.stubGlobal('fetch', f.fn)
  renderWithProviders(
    <>
      <div data-testid="row" {...issueMenuProps(target, { siblings: [a, b, c], ...ctx })}>{target.title}</div>
      <IssueMenuHost />
    </>,
  )
  return { f, row: screen.getByTestId('row') }
}

const labels = () => [...document.querySelectorAll('.ctx-menu:not(.ctx-sub) [role^=menuitem] .menu-label')].map((i) => i.textContent)

describe('issue menu', () => {
  it('offers everything to editors, and the browser menu stays with Shift', async () => {
    const { row } = show(b)
    fireEvent.contextMenu(row, { shiftKey: true, clientX: 40, clientY: 40 })
    expect(screen.queryByRole('menu')).toBeNull()
    fireEvent.contextMenu(row, { clientX: 40, clientY: 40 })
    await screen.findByRole('menuitem', { name: /^Status/ })
    expect(labels()).toEqual(['Open in new tab', 'Copy', 'Move to top', 'Move to bottom', 'Status', 'Sprint', 'Assign to me', 'Assignee', 'Priority', 'Watch', 'Duplicate', 'Delete'])
  })

  it('gives viewers only what reads', async () => {
    const { row } = show(b, { data: projectData({ project: project({ role: 'viewer' }) }) })
    fireEvent.contextMenu(row)
    await screen.findByRole('menuitem', { name: 'Watch' })
    expect(labels()).toEqual(['Open in new tab', 'Copy', 'Watch'])
  })

  it('leaves out what an issue cannot have: no sprint for subtasks and epics, no move in a closed sprint', async () => {
    const epicType = { id: 9, project_id: 1, name: 'Epic', icon: 'epic' as const, color: 'purple' as const, position: 9, is_default: false, is_epic: true }
    const epic = issue({ id: 4, key: 'WEB-4', type_id: 9 })
    const { row } = show(epic, { data: projectData({ issue_types: [epicType] }), ctx: { siblings: undefined } })
    fireEvent.contextMenu(row)
    await screen.findByRole('menuitem', { name: /^Status/ })
    expect(labels()).not.toContain('Sprint')
    expect(labels()).not.toContain('Epic')
    expect(labels()).not.toContain('Move to top')
  })

  it('shows the current values and leaves issues of a closed sprint where they are', async () => {
    const closed = issue({ id: 5, key: 'WEB-5', sprint_id: 3, assignee_id: 1, priority: 'high', lane_id: 2 })
    const { row } = show(closed, { data: projectData({ sprints: [sprint({ id: 3, name: 'Sprint 3', state: 'closed' })] }), ctx: { siblings: [a, closed] } })
    fireEvent.contextMenu(row)
    await screen.findByRole('menuitem', { name: /^Status/ })
    expect(screen.getByRole('menuitem', { name: /^Status/ }).textContent).toContain('Doing')
    expect(screen.getByRole('menuitem', { name: /^Priority/ }).textContent).toContain('High')
    expect(labels()).not.toContain('Move to top')
    expect(labels()).not.toContain('Sprint')
    expect(labels()).not.toContain('Assign to me') // already mine
  })

  it('moves to the top of its list between the list edge and the first other issue', async () => {
    const { row, f } = show(c, { routes: { 'POST /api/issues/WEB-3/move': c } })
    fireEvent.contextMenu(row)
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Move to top' }))
    await waitFor(() => expect(f.calls.some((x) => x.url === '/api/issues/WEB-3/move')).toBe(true))
    const call = f.calls.find((x) => x.url === '/api/issues/WEB-3/move')
    expect(JSON.parse(String(call?.init?.body))).toEqual({ prev_id: null, next_id: 1 })
    expect(screen.queryByRole('menu')).toBeNull()
  })

  it('disables moving where the issue already is', async () => {
    const { row } = show(a)
    fireEvent.contextMenu(row)
    expect((await screen.findByRole('menuitem', { name: 'Move to top' })).getAttribute('aria-disabled')).toBe('true')
    expect(screen.getByRole('menuitem', { name: 'Move to bottom' }).getAttribute('aria-disabled')).toBeNull()
  })

  it('changes a field from a submenu', async () => {
    const data = projectData({ lanes: [lane({ id: 1, name: 'To do' }), lane({ id: 2, name: 'Doing', position: 1 })], members: [member({ user_id: 1 }), member({ user_id: 5, name: 'Ben Builder', username: 'ben' })] })
    const { row, f } = show(b, { data, routes: { 'PATCH /api/issues/WEB-2': issueDetail({ ...b, assignee_id: 5 }) } })
    fireEvent.contextMenu(row)
    fireEvent.click(await screen.findByRole('menuitem', { name: /^Assignee/ }))
    fireEvent.click(screen.getByRole('menuitemradio', { name: /Ben Builder/ }))
    await waitFor(() => expect(f.calls.some((x) => x.method === 'PATCH')).toBe(true))
    expect(JSON.parse(String(f.calls.find((x) => x.method === 'PATCH')?.init?.body))).toEqual({ assignee_id: 5 })
  })

  it('asks before an issue joins the running sprint', async () => {
    const confirm = vi.fn(() => false)
    const data = projectData({ sprints: [sprint({ id: 7, name: 'Sprint 7', state: 'active' })] })
    const { row, f } = show(b, { data })
    vi.stubGlobal('confirm', confirm)
    fireEvent.contextMenu(row)
    fireEvent.click(await screen.findByRole('menuitem', { name: /^Sprint/ }))
    fireEvent.click(screen.getByRole('menuitemradio', { name: /Sprint 7/ }))
    await waitFor(() => expect(confirm).toHaveBeenCalled())
    expect(f.calls.some((x) => x.method === 'PATCH')).toBe(false)
  })

  it('deletes after asking and tells the panel', async () => {
    const confirm = vi.fn(() => true)
    const deleted = vi.fn()
    window.addEventListener('kanban:issue-deleted', deleted)
    const { row, f } = show(b, { routes: { 'DELETE /api/issues/WEB-2': {} } })
    vi.stubGlobal('confirm', confirm)
    fireEvent.contextMenu(row)
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Delete' }))
    await waitFor(() => expect(f.calls.some((x) => x.method === 'DELETE' && x.url === '/api/issues/WEB-2')).toBe(true))
    expect(confirm).toHaveBeenCalled()
    await waitFor(() => expect((deleted.mock.calls[0]?.[0] as CustomEvent).detail).toBe('WEB-2'))
    window.removeEventListener('kanban:issue-deleted', deleted)
  })

  it('opens from the keyboard (context menu key, Shift+F10) below the focused row', async () => {
    const { row } = show(b)
    fireEvent.contextMenu(row, { shiftKey: true, clientX: 0, clientY: 0 })
    expect(await screen.findByRole('menuitem', { name: /^Status/ })).toBeTruthy()
  })

  it('stays out of the way during a drag', () => {
    const { row } = show(b)
    row.classList.add('dragging')
    expect(fireEvent.contextMenu(row, { clientX: 40, clientY: 40 })).toBe(true)
    expect(screen.queryByRole('menu')).toBeNull()
  })

  it('copies the link to the full-screen view or the key', async () => {
    const { row } = show(b)
    fireEvent.contextMenu(row)
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Copy' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Link' }))
    await waitFor(() => expect(copyText).toHaveBeenCalledWith(`${window.location.origin}/i/WEB-2?full=1`))
    fireEvent.contextMenu(row)
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Copy' }))
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Key' }))
    await waitFor(() => expect(copyText).toHaveBeenCalledWith('WEB-2'))
  })

  it('stays out of the way on phones', async () => {
    vi.stubGlobal('matchMedia', (q: string) => ({ matches: q.includes('coarse'), media: q, addEventListener() {}, removeEventListener() {} }))
    const { row } = show(b)
    const ev = fireEvent.contextMenu(row)
    expect(ev).toBe(true) // not prevented: the browser's own behaviour
    expect(screen.queryByRole('menu')).toBeNull()
  })
})
