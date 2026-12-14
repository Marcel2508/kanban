// @vitest-environment jsdom
import { act, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { IssueType } from '../../api'
import { endPanelDrag } from '../../features/panel-drop/panelDrop'
import { issue, issueDetail, projectData } from '../../test/fixtures'
import { dragOver, dropOnto } from '../../test/panelDrop'
import { mockFetch, renderWithProviders } from '../../test/render'
import { Toaster } from '../ui'
import { Subtasks } from './Subtasks'

const type = (p: Partial<IssueType>): IssueType => ({ id: 1, project_id: 1, name: 'Task', icon: 'task', color: 'blue', position: 0, is_default: false, is_epic: false, ...p })
const data = projectData({ issue_types: [type({ id: 1, is_default: true }), type({ id: 7, name: 'Epic', is_epic: true })] })
const parent = issueDetail({ id: 1, key: 'WEB-1', title: 'Parent' })

let f: ReturnType<typeof mockFetch>
beforeEach(() => {
  f = mockFetch({ 'PATCH /api/issues/WEB-4': issueDetail({ id: 4, key: 'WEB-4' }) })
  vi.stubGlobal('fetch', f.fn)
})
afterEach(() => { act(() => { endPanelDrag(false) }); vi.unstubAllGlobals() })

const render = (over: { canEdit?: boolean; issue?: typeof parent } = {}) => {
  const onChange = vi.fn()
  const r = renderWithProviders(
    <><aside className="panel"><Subtasks issue={over.issue ?? parent} data={data} canEdit={over.canEdit ?? true} onChange={onChange} /></aside><Toaster /></>,
  )
  return { ...r, onChange, zone: () => r.container.querySelector<HTMLElement>('.drop-zone') }
}

describe('dropping a card on Subtasks', () => {
  it('makes it a subtask of the open issue, also when it was a subtask of another one', async () => {
    const { zone, onChange } = render()
    expect(dropOnto(zone()!, issue({ id: 4, key: 'WEB-4', parent_id: 9, parent_key: 'WEB-9' }))).toBe(true)
    await waitFor(() => expect(f.calls.find((c) => c.method === 'PATCH')).toBeTruthy())
    const call = f.calls.find((c) => c.method === 'PATCH')!
    expect(call.url).toBe('/api/issues/WEB-4')
    expect(JSON.parse(String(call.init?.body))).toEqual({ parent_id: 1 })
    expect(await screen.findByText('WEB-4 is now a subtask of WEB-1')).toBeTruthy()
    expect(onChange).toHaveBeenCalled()
  })

  it('outlines the section only for cards it takes', () => {
    const { zone } = render()
    dragOver(zone()!, issue({ id: 4 }))
    expect(zone()!.className).toContain('drop-over')
    act(() => { endPanelDrag(false) })
    expect(zone()!.className).not.toMatch(/drop-(ok|over)/)

    dragOver(zone()!, issue({ id: 5, type_id: 7 })) // an epic can't become a subtask
    expect(zone()!.className).not.toMatch(/drop-(ok|over)/)
  })

  it('takes nothing for viewers', () => {
    const { zone } = render({ canEdit: false })
    dropOnto(zone()!, issue({ id: 4, key: 'WEB-4' }))
    expect(zone()!.className).not.toMatch(/drop-(ok|over)/)
    expect(f.calls).toHaveLength(0)
  })

  it('is not there in a subtask (subtasks have no subtasks)', () => {
    const { zone } = render({ issue: issueDetail({ id: 1, key: 'WEB-1', parent_id: 9 }) })
    expect(zone()).toBeNull()
  })
})
