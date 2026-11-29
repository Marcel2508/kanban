// @vitest-environment jsdom
import { act, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { qk, type Label, type ProjectData } from '../../api'
import { projectData } from '../../test/fixtures'
import { mockFetch, renderWithProviders, testQueryClient } from '../../test/render'
import { LabelChips, LabelPicker } from './Labels'

const LABELS: Label[] = [
  { id: 1, project_id: 1, name: 'Bug', color: 'red' },
  { id: 2, project_id: 1, name: 'Frontend', color: 'blue' },
  { id: 3, project_id: 1, name: 'Customer', color: 'green' },
]

afterEach(() => vi.unstubAllGlobals())

describe('LabelChips', () => {
  it('shows the labels in project order and collapses the rest', () => {
    const { container } = renderWithProviders(<LabelChips labels={LABELS} ids={[3, 1, 2]} max={2} />)
    const chips = [...container.querySelectorAll('.label-chip')].map((c) => c.textContent)
    expect(chips).toEqual(['Bug', 'Frontend', '+1'])
    expect(container.querySelector('.lc-red')).toBeTruthy()
  })
  it('renders nothing without labels', () => {
    const { container } = renderWithProviders(<LabelChips labels={LABELS} ids={[]} />)
    expect(container.innerHTML).toBe('')
  })
})

describe('LabelPicker', () => {
  it('toggles labels and creates a new one from the search text', async () => {
    const f = mockFetch({ 'POST /api/projects/WEB/labels': { id: 9, project_id: 1, name: 'Urgent', color: 'teal' } })
    vi.stubGlobal('fetch', f.fn)
    const user = userEvent.setup()
    const onChange = vi.fn()
    renderWithProviders(<LabelPicker projectKey="WEB" labels={LABELS} value={[1]} canCreate onChange={onChange} />)
    await user.click(screen.getByRole('button', { name: 'Labels' }))
    await user.click(screen.getByRole('option', { name: 'Frontend' }))
    expect(onChange).toHaveBeenLastCalledWith([1, 2])
    await user.click(screen.getByRole('option', { name: 'Bug' }))
    expect(onChange).toHaveBeenLastCalledWith([])

    await user.type(screen.getByRole('textbox'), 'Urgent')
    await user.click(screen.getByRole('option', { name: 'Create label “Urgent”' }))
    expect(JSON.parse(String(f.calls.find((c) => c.method === 'POST')?.init?.body))).toEqual({ name: 'Urgent' })
    expect(onChange).toHaveBeenLastCalledWith([1, 9])
  })

  it('builds quick toggles on each other and saves one change at a time', async () => {
    const user = userEvent.setup()
    let settle = () => {}
    const onChange = vi.fn(() => new Promise<void>((r) => { settle = r }))
    renderWithProviders(<LabelPicker projectKey="WEB" labels={LABELS} value={[1]} onChange={onChange} />)
    await user.click(screen.getByRole('button', { name: 'Labels' }))
    await user.click(screen.getByRole('option', { name: 'Frontend' }))
    await user.click(screen.getByRole('option', { name: 'Customer' }))
    // the second toggle waits for the first save and keeps its label
    expect(onChange).toHaveBeenCalledTimes(1)
    expect(onChange).toHaveBeenLastCalledWith([1, 2])
    expect(screen.getByRole('option', { name: 'Customer' }).getAttribute('aria-selected')).toBe('true')
    await act(async () => settle())
    expect(onChange).toHaveBeenCalledTimes(2)
    expect(onChange).toHaveBeenLastCalledWith([1, 2, 3])
  })

  it('ignores ids of deleted labels', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    renderWithProviders(<LabelPicker projectKey="WEB" labels={LABELS} value={[99, 1]} onChange={onChange} />)
    expect(screen.getByRole('button', { name: 'Labels' }).textContent).toBe('Bug')
    await user.click(screen.getByRole('button', { name: 'Labels' }))
    await user.click(screen.getByRole('option', { name: 'Frontend' }))
    expect(onChange).toHaveBeenLastCalledWith([1, 2])
  })

  it('offers "create" only for new names the server accepts and adds the label to the project', async () => {
    const f = mockFetch({ 'POST /api/projects/WEB/labels': { id: 9, project_id: 1, name: 'Needs review', color: 'teal' } })
    vi.stubGlobal('fetch', f.fn)
    const user = userEvent.setup()
    const client = testQueryClient()
    client.setQueryData(qk.project('WEB'), projectData({ labels: LABELS }))
    renderWithProviders(<LabelPicker projectKey="WEB" labels={LABELS} value={[]} canCreate onChange={() => {}} />, { client })
    await user.click(screen.getByRole('button', { name: 'Labels' }))
    const search = screen.getByRole('textbox')
    await user.type(search, 'bug')
    expect(screen.queryByRole('option', { name: /Create label/ })).toBeNull()
    await user.clear(search)
    await user.type(search, 'x'.repeat(41))
    expect(screen.queryByRole('option', { name: /Create label/ })).toBeNull()
    await user.clear(search)
    await user.type(search, '  Needs   review ')
    await user.click(screen.getByRole('option', { name: 'Create label “Needs review”' }))
    expect(JSON.parse(String(f.calls.find((c) => c.method === 'POST')?.init?.body))).toEqual({ name: 'Needs review' })
    expect(client.getQueryData<ProjectData>(qk.project('WEB'))?.labels.map((l) => l.id)).toContain(9)
  })
})
