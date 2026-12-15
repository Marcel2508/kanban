// @vitest-environment jsdom
import { act, screen, waitFor } from '@testing-library/react'
import type { DragStart, DropResult } from '@hello-pangea/dnd'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { issue, issueDetail, projectData } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import { Toaster } from '../../components/ui'
import IssueLinks from './IssueLinks'

// Dragging itself needs a browser: this seam renders the rows plainly, marks the ones that can be dragged
// and hands the test the callbacks of the links' DragDropContext.
let ctx: { onDragStart: (s: DragStart) => void; onDragEnd: (r: DropResult) => void } | null = null
vi.mock('@hello-pangea/dnd', () => ({
  DragDropContext: ({ onDragStart, onDragEnd, children }: { onDragStart: (s: DragStart) => void; onDragEnd: (r: DropResult) => void; children: ReactNode }) => {
    ctx = { onDragStart, onDragEnd }
    return children
  },
  Droppable: ({ children }: { children: (p: unknown, s: unknown) => ReactNode }) =>
    children({ innerRef: () => {}, droppableProps: {}, placeholder: null }, { isDraggingOver: false }),
  Draggable: ({ isDragDisabled, children }: { isDragDisabled?: boolean; children: (p: unknown, s: unknown) => ReactNode }) =>
    children({ innerRef: () => {}, draggableProps: { 'data-draggable': String(!isDragDisabled) }, dragHandleProps: null }, { isDragging: false }),
}))

const rel = { id: 7, type: 'relates', source_id: 2, target_id: 1, source_key: 'WEB-2', target_key: 'WEB-1', created_at: '' }
const blk = { id: 8, type: 'blocks', source_id: 1, target_id: 3, source_key: 'WEB-1', target_key: 'WEB-3', created_at: '' }
const hidden = { id: 9, type: 'blocks', source_id: 0, target_id: 1, source_key: 'SEC-2', target_key: 'WEB-1', created_at: '', foreign: { hidden: true, key: 'SEC-2', done: false } }
const routes = {
  'GET /api/projects': [{ id: 1, key: 'WEB', name: 'Website', role: 'member' }],
  'GET /api/projects/WEB/links': [rel, blk, hidden],
  'GET /api/projects/WEB/issues': [issue({ id: 2, key: 'WEB-2', title: 'Two' }), issue({ id: 3, key: 'WEB-3', title: 'Three' })],
  'GET /api/projects/WEB/issues?include_closed=1': [issue({ id: 2, key: 'WEB-2', title: 'Two' }), issue({ id: 3, key: 'WEB-3', title: 'Three' })],
}
let f: ReturnType<typeof mockFetch>
const setup = (patch: unknown, canEdit = true) => {
  f = mockFetch({ ...routes, 'PATCH /api/links/7': patch })
  vi.stubGlobal('fetch', f.fn)
  renderWithProviders(<><IssueLinks issue={issueDetail({ id: 1, key: 'WEB-1' })} data={projectData()} canEdit={canEdit} /><Toaster /></>)
}
const draggable = (text: string) => screen.getByText(text).closest('.link-row')!.getAttribute('data-draggable')
// jsdom lays nothing out: each group gets a 100px band, in LINK_KINDS order
const KINDS = ['blocks', 'blocked_by', 'duplicates', 'duplicated_by', 'relates']
const dropOn = async (id: number, from: string, to: string) => {
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
    const top = KINDS.indexOf(this.dataset.linkKind ?? '') * 100
    return { left: 0, right: 300, top, bottom: top + 90, width: 300, height: 90, x: 0, y: top, toJSON: () => ({}) }
  })
  act(() => ctx!.onDragStart({ draggableId: String(id), source: { droppableId: from, index: 0 } } as DragStart))
  act(() => { window.dispatchEvent(new MouseEvent('pointermove', { clientX: 50, clientY: KINDS.indexOf(to) * 100 + 40 })) })
  // the library has no place for it (no group takes it as a list place): the pointer decides
  await act(() => ctx!.onDragEnd({ reason: 'DROP', draggableId: String(id), source: { droppableId: from, index: 0 }, destination: null } as DropResult))
}
const linkGets = () => f.calls.filter((c) => c.method === 'GET' && c.url === '/api/projects/WEB/links').length

beforeEach(() => { ctx = null })
afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks() })

describe('dragging a link to another group', () => {
  it('changes its type from this issue’s side, says so and refetches', async () => {
    setup({ ...rel, type: 'blocks', source_id: 1, target_id: 2, source_key: 'WEB-1', target_key: 'WEB-2' })
    await screen.findByText('Two')
    const before = linkGets()
    await dropOn(7, 'relates', 'blocks')
    expect(await screen.findByText('WEB-1 now blocks WEB-2')).toBeTruthy()
    const patch = f.calls.find((c) => c.method === 'PATCH')!
    expect(JSON.parse(String(patch.init?.body))).toEqual({ issue_key: 'WEB-1', type: 'blocks' })
    await waitFor(() => expect(linkGets()).toBeGreaterThan(before))
  })

  it('says why when the server refuses, without the success message', async () => {
    setup(new Response(JSON.stringify({ error: 'link_exists' }), { status: 409 }))
    await screen.findByText('Two')
    await dropOn(7, 'relates', 'blocks')
    expect(await screen.findByText('This link already exists.')).toBeTruthy()
    expect(screen.queryByText('WEB-1 now blocks WEB-2')).toBeNull()
  })

  it('going back to its own group changes nothing', async () => {
    setup({})
    await screen.findByText('Two')
    await dropOn(7, 'relates', 'relates')
    expect(f.calls.some((c) => c.method === 'PATCH')).toBe(false)
  })

  it('only members drag, and never a link to an issue they cannot see', async () => {
    setup({})
    await screen.findByText('Two')
    expect(draggable('Two')).toBe('true')
    expect(draggable('SEC-2')).toBe('false')
  })

  it('viewers drag nothing', async () => {
    setup({}, false)
    await screen.findByText('Two')
    expect(draggable('Two')).toBe('false')
    expect(draggable('Three')).toBe('false')
  })
})
