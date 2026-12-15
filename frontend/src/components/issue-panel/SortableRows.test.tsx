// @vitest-environment jsdom
import { render, renderHook, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { qk, type IssueDetail } from '../../api'
import { I18nProvider } from '../../i18n'
import { issue, issueDetail } from '../../test/fixtures'
import { mockFetch, testQueryClient } from '../../test/render'
import { Toaster } from '../ui'
import { isOutside, OUT_MARGIN, sortableDrop, usePanelReorder } from './SortableRows'

const a = issue({ id: 1, key: 'WEB-1' })
const b = issue({ id: 2, key: 'WEB-2' })
const c = issue({ id: 3, key: 'WEB-3' })
const drop = (id: number, from: number, to: number | null, reason: 'DROP' | 'CANCEL' = 'DROP') => ({
  reason, draggableId: String(id), source: { droppableId: 'l', index: from }, destination: to === null ? null : { droppableId: 'l', index: to },
})

describe('sortableDrop', () => {
  it('moves an item between its new neighbours', () => {
    expect(sortableDrop([a, b, c], drop(3, 2, 0), false)).toEqual({ kind: 'reorder', item: c, prev: null, next: a, order: [c, a, b] })
    expect(sortableDrop([a, b, c], drop(1, 0, 1), false)).toEqual({ kind: 'reorder', item: a, prev: b, next: c, order: [b, a, c] })
    expect(sortableDrop([a, b, c], drop(1, 0, 2), false)).toEqual({ kind: 'reorder', item: a, prev: c, next: null, order: [b, c, a] })
  })
  it('lets go with the pointer well outside the list: out, even where the row still overlaps it; just off its edge: nothing', () => {
    expect(sortableDrop([a, b, c], drop(2, 1, null), true)).toEqual({ kind: 'out', item: b })
    expect(sortableDrop([a, b, c], drop(2, 1, 0), true)).toEqual({ kind: 'out', item: b })
    expect(sortableDrop([a, b, c], drop(2, 1, null), false)).toBeNull()
  })
  it('does nothing when cancelled, at the same place or for an unknown item', () => {
    expect(sortableDrop([a, b, c], drop(2, 1, null, 'CANCEL'), true)).toBeNull()
    expect(sortableDrop([a, b, c], drop(2, 1, 1), false)).toBeNull()
    expect(sortableDrop([a, b, c], drop(9, 1, 0), true)).toBeNull()
  })
})

describe('isOutside', () => {
  const box = { left: 100, top: 100, right: 300, bottom: 200 }
  it('only beyond OUT_MARGIN, on every side', () => {
    expect(isOutside(box, 300 + OUT_MARGIN - 4, 150)).toBe(false)
    expect(isOutside(box, 300 + OUT_MARGIN + 6, 150)).toBe(true)
    expect(isOutside(box, 100 - OUT_MARGIN - 6, 150)).toBe(true)
    expect(isOutside(box, 150, 100 - OUT_MARGIN - 6)).toBe(true)
    expect(isOutside(box, 150, 200 + OUT_MARGIN + 6)).toBe(true)
    expect(isOutside(box, 150, 150)).toBe(false)
  })
})

describe('usePanelReorder', () => {
  afterEach(() => vi.unstubAllGlobals())
  const parent = issueDetail({ key: 'WEB-9', subtasks: [a, b, c] })
  /** `move` / `refetch`: the answers to the move and to a refetch of the parent (a Promise holds them back) */
  const setup = ({ move, refetch = parent }: { move: unknown; refetch?: unknown }) => {
    const f = mockFetch({ 'POST /api/issues/WEB-3/move': () => move, 'GET /api/issues/WEB-9': () => refetch })
    vi.stubGlobal('fetch', f.fn)
    const client = testQueryClient()
    client.setQueryData(qk.issue('WEB-9'), parent)
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}><I18nProvider lang="en">{children}</I18nProvider></QueryClientProvider>
    const hook = renderHook(() => usePanelReorder(parent, 'subtasks'), { wrapper })
    const keys = () => client.getQueryData<IssueDetail>(qk.issue('WEB-9'))!.subtasks.map((i) => i.key)
    const stale = () => client.getQueryState(qk.issue('WEB-9'))!.isInvalidated
    return { f, client, hook, reorder: hook.result.current, keys, stale }
  }
  const held = <T,>() => {
    let release!: (v: T) => void
    const promise = new Promise<T>((r) => { release = r })
    return { promise, release }
  }
  const refused = () => new Response(JSON.stringify({ error: 'forbidden' }), { status: 403 })

  it('shows the new order at once, moves the issue between its neighbours and refetches the parent', async () => {
    const answer = held<unknown>()
    const { f, reorder, keys, stale } = setup({ move: answer.promise })
    const done = reorder(c, null, a, [c, a, b])
    await waitFor(() => expect(keys()).toEqual(['WEB-3', 'WEB-1', 'WEB-2'])) // while the server has not answered
    answer.release(c)
    await done
    expect(JSON.parse(String(f.calls.find((x) => x.method === 'POST')!.init?.body))).toEqual({ prev_id: null, next_id: 1 })
    expect(stale()).toBe(true)
  })

  it('puts the old order back when the server refuses', async () => {
    const { reorder, keys } = setup({ move: refused() })
    await reorder(c, null, a, [c, a, b])
    expect(keys()).toEqual(['WEB-1', 'WEB-2', 'WEB-3'])
  })

  it('rolls back, says why and refetches also when the panel closed meanwhile', async () => {
    render(<Toaster />)
    const answer = held<Response>()
    const { hook, reorder, keys, stale } = setup({ move: answer.promise })
    const done = reorder(c, null, a, [c, a, b])
    await waitFor(() => expect(keys()).toEqual(['WEB-3', 'WEB-1', 'WEB-2']))
    hook.unmount()
    answer.release(refused())
    await done
    expect(keys()).toEqual(['WEB-1', 'WEB-2', 'WEB-3'])
    expect(stale()).toBe(true)
    await waitFor(() => expect(document.querySelector('.toast-err')).toBeTruthy())
  })

  it('reorders an epic’s issues in its children', async () => {
    const epic = issueDetail({ key: 'WEB-9', children: [a, b, c] })
    const f = mockFetch({ 'POST /api/issues/WEB-1/move': a, 'GET /api/issues/WEB-9': epic })
    vi.stubGlobal('fetch', f.fn)
    const client = testQueryClient()
    client.setQueryData(qk.issue('WEB-9'), epic)
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}><I18nProvider lang="en">{children}</I18nProvider></QueryClientProvider>
    const { result } = renderHook(() => usePanelReorder(epic, 'children'), { wrapper })
    const done = result.current(a, c, null, [b, c, a])
    await waitFor(() => expect(client.getQueryData<IssueDetail>(qk.issue('WEB-9'))!.children!.map((i) => i.key)).toEqual(['WEB-2', 'WEB-3', 'WEB-1']))
    await done
    expect(JSON.parse(String(f.calls.find((x) => x.method === 'POST')!.init?.body))).toEqual({ prev_id: 3, next_id: null })
  })

  it('a refetch already running cannot undo the new order', async () => {
    const old = held<unknown>()
    const { client, reorder, keys } = setup({ move: c, refetch: old.promise })
    const running = client.refetchQueries({ queryKey: qk.issue('WEB-9') })
    const done = reorder(c, null, a, [c, a, b])
    old.release(parent) // the old order arrives late
    await running
    await waitFor(() => expect(keys()).toEqual(['WEB-3', 'WEB-1', 'WEB-2']))
    await done
  })
})
