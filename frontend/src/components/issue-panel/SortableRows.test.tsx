// @vitest-environment jsdom
import { act, renderHook, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { qk, type IssueDetail } from '../../api'
import { I18nProvider } from '../../i18n'
import { issue, issueDetail } from '../../test/fixtures'
import { mockFetch, testQueryClient } from '../../test/render'
import { OUT_MARGIN, sortableDrop, useOutsideTracker, usePanelReorder } from './SortableRows'

const a = issue({ id: 1, key: 'WEB-1' })
const b = issue({ id: 2, key: 'WEB-2' })
const c = issue({ id: 3, key: 'WEB-3' })
const drop = (id: number, from: number, to: number | null, reason: 'DROP' | 'CANCEL' = 'DROP') => ({
  reason, draggableId: String(id), source: { droppableId: 'l', index: from }, destination: to === null ? null : { droppableId: 'l', index: to },
})

describe('sortableDrop', () => {
  it('moves an item between its new neighbours', () => {
    expect(sortableDrop([a, b, c], drop(3, 2, 0), true)).toEqual({ kind: 'reorder', item: c, prev: null, next: a, order: [c, a, b] })
    expect(sortableDrop([a, b, c], drop(1, 0, 1), true)).toEqual({ kind: 'reorder', item: a, prev: b, next: c, order: [b, a, c] })
    expect(sortableDrop([a, b, c], drop(1, 0, 2), true)).toEqual({ kind: 'reorder', item: a, prev: c, next: null, order: [b, c, a] })
  })
  it('lets go well outside the list: out; just off its edge (overshooting the first place): nothing', () => {
    expect(sortableDrop([a, b, c], drop(2, 1, null), true)).toEqual({ kind: 'out', item: b })
    expect(sortableDrop([a, b, c], drop(2, 1, null), false)).toBeNull()
  })
  it('does nothing when cancelled, at the same place or for an unknown item', () => {
    expect(sortableDrop([a, b, c], drop(2, 1, null, 'CANCEL'), true)).toBeNull()
    expect(sortableDrop([a, b, c], drop(2, 1, 1), true)).toBeNull()
    expect(sortableDrop([a, b, c], drop(9, 1, 0), true)).toBeNull()
  })
})

describe('usePanelReorder', () => {
  afterEach(() => vi.unstubAllGlobals())
  const parent = issueDetail({ key: 'WEB-9', subtasks: [a, b, c] })
  const setup = (moveAnswer: unknown) => {
    const f = mockFetch({ 'POST /api/issues/WEB-3/move': moveAnswer, 'GET /api/issues/WEB-9': parent })
    vi.stubGlobal('fetch', f.fn)
    const client = testQueryClient()
    client.setQueryData(qk.issue('WEB-9'), parent)
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}><I18nProvider lang="en">{children}</I18nProvider></QueryClientProvider>
    const { result } = renderHook(() => usePanelReorder(parent, 'subtasks'), { wrapper })
    const keys = () => client.getQueryData<IssueDetail>(qk.issue('WEB-9'))!.subtasks.map((i) => i.key)
    return { f, reorder: result.current, keys }
  }

  it('shows the new order at once and moves the issue between its neighbours', async () => {
    const { f, reorder, keys } = setup(c)
    reorder(c, null, a, [c, a, b])
    expect(keys()).toEqual(['WEB-3', 'WEB-1', 'WEB-2'])
    await waitFor(() => expect(f.calls.some((x) => x.method === 'POST')).toBe(true))
    expect(JSON.parse(String(f.calls.find((x) => x.method === 'POST')!.init?.body))).toEqual({ prev_id: null, next_id: 1 })
  })

  it('puts the old order back when the server refuses', async () => {
    const { reorder, keys } = setup(new Response(JSON.stringify({ error: 'forbidden' }), { status: 403 }))
    reorder(c, null, a, [c, a, b])
    expect(keys()).toEqual(['WEB-3', 'WEB-1', 'WEB-2'])
    await waitFor(() => expect(keys()).toEqual(['WEB-1', 'WEB-2', 'WEB-3']))
  })
})

describe('useOutsideTracker', () => {
  const setup = () => {
    const el = document.createElement('div')
    el.getBoundingClientRect = () => ({ left: 100, top: 100, right: 300, bottom: 200, width: 200, height: 100, x: 100, y: 100, toJSON: () => ({}) })
    const { result } = renderHook(() => useOutsideTracker({ current: el }))
    const move = (x: number, y = 150) => act(() => { window.dispatchEvent(new MouseEvent('pointermove', { clientX: x, clientY: y })) })
    return { result, move }
  }

  it('counts as outside only beyond OUT_MARGIN', () => {
    const { result, move } = setup()
    act(() => result.current.start())
    move(300 + OUT_MARGIN - 4)
    expect(result.current.out).toBe(false)
    move(300 + OUT_MARGIN + 6)
    expect(result.current.out).toBe(true)
    expect(result.current.isOutside()).toBe(true)
    move(150, 100 - OUT_MARGIN - 6) // above
    expect(result.current.out).toBe(true)
    move(150)
    expect(result.current.out).toBe(false)
  })

  it('stops listening after the drag, also when it re-rendered meanwhile', () => {
    const { result, move } = setup()
    act(() => result.current.start())
    move(400) // outside: re-renders
    act(() => result.current.stop())
    expect(result.current.out).toBe(false)
    move(400)
    expect(result.current.out).toBe(false)
    expect(result.current.isOutside()).toBe(false)
  })
})
