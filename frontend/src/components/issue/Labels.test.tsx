// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Label } from '../../api'
import { mockFetch, renderWithProviders } from '../../test/render'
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
})
