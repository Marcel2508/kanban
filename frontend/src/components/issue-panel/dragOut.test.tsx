// @vitest-environment jsdom
import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { ComponentProps } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { IssueType } from '../../api'
import { issue, issueDetail, projectData } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import { Toaster } from '../ui'
import { EpicChildren } from './EpicChildren'
import { Subtasks } from './Subtasks'

// Dragging itself needs a browser; this seam pulls an item out with a click, so the handlers are tested.
vi.mock('./SortableRows', async (original) => {
  const real = await original<typeof import('./SortableRows')>()
  return {
    ...real,
    SortableRows: ({ items, onDragOut, children }: ComponentProps<typeof real.SortableRows>) => (
      <div>
        {items.map((i) => <button key={i.id} onClick={() => onDragOut(i)}>{`pull out ${i.key}`}</button>)}
        {children}
      </div>
    ),
  }
})

const type = (p: Partial<IssueType>): IssueType => ({ id: 1, project_id: 1, name: 'Task', icon: 'task', color: 'blue', position: 0, is_default: false, is_epic: false, ...p })
const data = projectData({ issue_types: [type({ id: 1, is_default: true }), type({ id: 7, name: 'Epic', is_epic: true })] })

let f: ReturnType<typeof mockFetch>
beforeEach(() => {
  f = mockFetch({
    'PATCH /api/issues/WEB-4': issueDetail({ id: 4, key: 'WEB-4' }),
    'POST /api/issues/WEB-4/links': { id: 1 },
    'PATCH /api/issues/WEB-3': issueDetail({ id: 3, key: 'WEB-3' }),
    'GET /api/projects/WEB/issues': [],
  })
  vi.stubGlobal('fetch', f.fn)
})
afterEach(() => vi.unstubAllGlobals())
const refused = () => new Response(JSON.stringify({ error: 'forbidden' }), { status: 403 })
const patches = (url: string) => f.calls.filter((c) => c.method === 'PATCH' && c.url === url).map((c) => JSON.parse(String(c.init?.body)))

describe('pulling a subtask out of its parent’s list', () => {
  const parent = issueDetail({ id: 1, key: 'WEB-1', epic_id: 10, subtasks: [issue({ id: 4, key: 'WEB-4', parent_id: 1, parent_key: 'WEB-1' })] })

  it('asks, then detaches it keeping the parent’s epic and links it to the parent', async () => {
    const confirm = vi.fn(() => true)
    vi.stubGlobal('confirm', confirm) // confirmDialog without a DialogHost
    renderWithProviders(<><Subtasks issue={parent} data={data} canEdit onChange={() => {}} /><Toaster /></>)
    fireEvent.click(screen.getByRole('button', { name: 'pull out WEB-4' }))
    expect(await screen.findByText('WEB-4 is now an issue of its own')).toBeTruthy()
    expect(confirm).toHaveBeenCalledWith('Detach as a separate issue?')
    expect(patches('/api/issues/WEB-4')).toEqual([{ parent_id: null, epic_id: 10 }])
    expect(f.calls.some((c) => c.method === 'POST' && c.url === '/api/issues/WEB-4/links')).toBe(true)
  })

  it('says why when the server refuses, and links nothing', async () => {
    vi.stubGlobal('confirm', () => true)
    f = mockFetch({ 'PATCH /api/issues/WEB-4': refused(), 'GET /api/projects/WEB/issues': [] })
    vi.stubGlobal('fetch', f.fn)
    renderWithProviders(<><Subtasks issue={parent} data={data} canEdit onChange={() => {}} /><Toaster /></>)
    fireEvent.click(screen.getByRole('button', { name: 'pull out WEB-4' }))
    await waitFor(() => expect(document.querySelector('.toast-err')).toBeTruthy())
    expect(screen.queryByText('WEB-4 is now an issue of its own')).toBeNull()
    expect(f.calls.some((c) => c.method === 'POST')).toBe(false)
  })

  it('changes nothing when the question is cancelled', async () => {
    vi.stubGlobal('confirm', () => false)
    renderWithProviders(<Subtasks issue={parent} data={data} canEdit onChange={() => {}} />)
    fireEvent.click(screen.getByRole('button', { name: 'pull out WEB-4' }))
    await new Promise((r) => setTimeout(r, 0))
    expect(f.calls.filter((c) => c.method !== 'GET')).toEqual([])
  })
})

describe('pulling an issue out of an epic’s list', () => {
  it('takes it out of the epic at once; Undo puts it back', async () => {
    const epic = issueDetail({ id: 10, key: 'WEB-10', type_id: 7, children: [issue({ id: 3, key: 'WEB-3', epic_id: 10 })] })
    renderWithProviders(<><EpicChildren issue={epic} data={data} canEdit /><Toaster /></>)
    fireEvent.click(screen.getByRole('button', { name: 'pull out WEB-3' }))
    await waitFor(() => expect(patches('/api/issues/WEB-3')).toEqual([{ epic_id: null }]))
    expect(await screen.findByText('WEB-3 is no longer in WEB-10')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    await waitFor(() => expect(patches('/api/issues/WEB-3')).toEqual([{ epic_id: null }, { epic_id: 10 }]))
    expect(screen.queryByText('WEB-3 is no longer in WEB-10')).toBeNull()
  })

  it('says why when Undo is refused', async () => {
    const epic = issueDetail({ id: 10, key: 'WEB-10', type_id: 7, children: [issue({ id: 3, key: 'WEB-3', epic_id: 10 })] })
    let undo = false
    f = mockFetch({
      'PATCH /api/issues/WEB-3': () => (undo ? refused() : issueDetail({ id: 3, key: 'WEB-3' })),
      'GET /api/projects/WEB/issues': [],
    })
    vi.stubGlobal('fetch', f.fn)
    renderWithProviders(<><EpicChildren issue={epic} data={data} canEdit /><Toaster /></>)
    fireEvent.click(screen.getByRole('button', { name: 'pull out WEB-3' }))
    await screen.findByText('WEB-3 is no longer in WEB-10')
    undo = true
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    await waitFor(() => expect(document.querySelector('.toast-err')).toBeTruthy())
    expect(patches('/api/issues/WEB-3')).toEqual([{ epic_id: null }, { epic_id: 10 }])
  })
})
