// @vitest-environment jsdom
import { renderHook, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { qk } from '../../api'
import { Toaster } from '../../components/ui'
import { I18nProvider } from '../../i18n'
import { mockFetch, testQueryClient } from '../../test/render'
import type { IssueLink } from './api'
import { groupAt, linkDrop, linksOf, useRetypeLink, type LinkEntry } from './hooks'

const rel: IssueLink = { id: 7, type: 'relates', source_id: 1, target_id: 2, source_key: 'WEB-1', target_key: 'WEB-2', created_at: '' }

describe('linkDrop', () => {
  const entries: LinkEntry[] = linksOf([rel], 2) // WEB-2's view: relates WEB-1
  const r = (reason: 'DROP' | 'CANCEL' = 'DROP') => ({ reason, draggableId: '7' })
  it('a link let go with the pointer over another group: that type', () => {
    expect(linkDrop(entries, r(), 'blocked_by')).toEqual({ entry: entries[0], to: 'blocked_by' })
  })
  it('nothing over its own group, outside the groups, cancelled or for an unknown link', () => {
    expect(linkDrop(entries, r(), 'relates')).toBeNull()
    expect(linkDrop(entries, r(), null)).toBeNull()
    expect(linkDrop(entries, r('CANCEL'), 'blocks')).toBeNull()
    expect(linkDrop(entries, { ...r(), draggableId: '99' }, 'blocks')).toBeNull()
  })
})

describe('groupAt', () => {
  const list = document.createElement('div')
  for (const [kind, top] of [['blocks', 0], ['relates', 60]] as const) {
    const g = document.createElement('div')
    g.dataset.linkKind = kind
    g.getBoundingClientRect = () => ({ left: 0, right: 300, top, bottom: top + 50, width: 300, height: 50, x: 0, y: top, toJSON: () => ({}) })
    list.append(g)
  }
  it('the group under the point; in the gap between two, the nearer one', () => {
    expect(groupAt(list, 10, 20)).toBe('blocks')
    expect(groupAt(list, 10, 80)).toBe('relates')
    expect(groupAt(list, 10, 53)).toBe('blocks')
    expect(groupAt(list, 10, 57)).toBe('relates')
  })
  it('nothing beside the groups or without a list', () => {
    expect(groupAt(list, 320, 20)).toBeNull()
    expect(groupAt(list, 10, 130)).toBeNull()
    expect(groupAt(null, 10, 20)).toBeNull()
  })
})

describe('useRetypeLink', () => {
  afterEach(() => vi.unstubAllGlobals())
  const other: IssueLink = { id: 8, type: 'relates', source_id: 2, target_id: 3, source_key: 'WEB-2', target_key: 'WEB-3', created_at: '' }
  const setup = (answer: unknown) => {
    const f = mockFetch({ 'PATCH /api/links/7': () => answer })
    vi.stubGlobal('fetch', f.fn)
    const client = testQueryClient()
    client.setQueryData(qk.links('WEB'), [rel, other])
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}><I18nProvider lang="en">{children}<Toaster /></I18nProvider></QueryClientProvider>
    const { result } = renderHook(() => useRetypeLink('WEB', { id: 2, key: 'WEB-2' }), { wrapper })
    const cached = (id = 7) => client.getQueryData<IssueLink[]>(qk.links('WEB'))!.find((l) => l.id === id)!
    const stale = () => client.getQueryState(qk.links('WEB'))!.isInvalidated
    return { f, client, retype: result.current, cached, stale }
  }
  const refused = () => new Response(JSON.stringify({ error: 'link_exists' }), { status: 409 })

  it('shows the new type at once and saves it from the issue’s side', async () => {
    const { f, retype, cached } = setup({ ...rel, type: 'blocks' })
    const saved = retype(7, 'blocked_by')
    await waitFor(() => expect(cached()).toMatchObject({ type: 'blocks', source_id: 1, target_id: 2 }))
    expect(await saved).toBe(true)
    expect(JSON.parse(String(f.calls[0]!.init?.body))).toEqual({ issue_key: 'WEB-2', type: 'blocked_by' })
  })

  it('puts only this link back when the server refuses, says why and refetches', async () => {
    let release!: (r: Response) => void
    const { client, retype, cached, stale } = setup(new Promise<Response>((r) => { release = r }))
    const saved = retype(7, 'blocked_by')
    await waitFor(() => expect(cached().type).toBe('blocks'))
    // meanwhile another link changed (a live update)
    client.setQueryData<IssueLink[]>(qk.links('WEB'), (ls) => ls!.map((l) => (l.id === 8 ? { ...l, type: 'duplicates' } : l)))
    release(refused())
    expect(await saved).toBe(false)
    expect(cached()).toEqual(rel)
    expect(cached(8).type).toBe('duplicates')
    expect(stale()).toBe(true)
    expect(await screen.findByText('This link already exists.')).toBeTruthy()
  })

  it('a refetch already running cannot undo the new type', async () => {
    let release!: (v: IssueLink[]) => void
    const { client, retype, cached } = setup({ ...rel, type: 'blocks' })
    const running = client.fetchQuery({ queryKey: qk.links('WEB'), queryFn: () => new Promise<IssueLink[]>((r) => { release = r }), staleTime: 0 })
      .catch(() => undefined) // cancelled by the retype
    const saved = retype(7, 'blocked_by')
    release([rel, other]) // the old type arrives late
    await running
    expect(await saved).toBe(true)
    expect(cached().type).toBe('blocks')
  })
})
