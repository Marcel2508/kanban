// @vitest-environment jsdom
import { renderHook, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { qk } from '../../api'
import { I18nProvider } from '../../i18n'
import { mockFetch, testQueryClient } from '../../test/render'
import type { IssueLink } from './api'
import { linkDrop, linksOf, useRetypeLink, type LinkEntry } from './hooks'

const rel: IssueLink = { id: 7, type: 'relates', source_id: 1, target_id: 2, source_key: 'WEB-1', target_key: 'WEB-2', created_at: '' }

describe('linkDrop', () => {
  const entries: LinkEntry[] = linksOf([rel], 2) // WEB-2's view: relates WEB-1
  const r = (to: string | null, reason: 'DROP' | 'CANCEL' = 'DROP') => ({ reason, draggableId: '7', destination: to ? { droppableId: to, index: 0 } : null })
  it('a link let go on another group: that type', () => {
    expect(linkDrop(entries, r('blocked_by'))).toEqual({ entry: entries[0], to: 'blocked_by' })
  })
  it('nothing for its own group, outside the groups, cancelled or an unknown link', () => {
    expect(linkDrop(entries, r('relates'))).toBeNull()
    expect(linkDrop(entries, r(null))).toBeNull()
    expect(linkDrop(entries, r('blocks', 'CANCEL'))).toBeNull()
    expect(linkDrop(entries, { ...r('blocks'), draggableId: '99' })).toBeNull()
  })
})

describe('useRetypeLink', () => {
  afterEach(() => vi.unstubAllGlobals())
  const setup = (answer: unknown) => {
    const f = mockFetch({ 'PATCH /api/links/7': answer })
    vi.stubGlobal('fetch', f.fn)
    const client = testQueryClient()
    client.setQueryData(qk.links('WEB'), [rel])
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}><I18nProvider lang="en">{children}</I18nProvider></QueryClientProvider>
    const { result } = renderHook(() => useRetypeLink('WEB', { id: 2, key: 'WEB-2' }), { wrapper })
    const cached = () => client.getQueryData<IssueLink[]>(qk.links('WEB'))![0]!
    return { f, retype: result.current, cached }
  }

  it('shows the new type at once and saves it from the issue’s side', async () => {
    const { f, retype, cached } = setup({ ...rel, type: 'blocks' })
    const saved = retype(7, 'blocked_by')
    await waitFor(() => expect(cached()).toMatchObject({ type: 'blocks', source_id: 1, target_id: 2 }))
    expect(await saved).toBe(true)
    expect(JSON.parse(String(f.calls[0]!.init?.body))).toEqual({ issue_key: 'WEB-2', type: 'blocked_by' })
  })

  it('puts it back when the server refuses', async () => {
    const { retype, cached } = setup(new Response(JSON.stringify({ error: 'link_exists' }), { status: 409 }))
    expect(await retype(7, 'blocked_by')).toBe(false)
    expect(cached()).toEqual(rel)
  })
})
