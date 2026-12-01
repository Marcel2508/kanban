// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { IssueType } from '../../api'
import { renderWithProviders } from '../../test/render'
import { TypeIcon, TypePicker } from './Types'

const TYPES: IssueType[] = [
  { id: 1, project_id: 1, name: 'Task', icon: 'task', color: 'blue', position: 0, is_default: true, is_epic: false },
  { id: 2, project_id: 1, name: 'Bug', icon: 'bug', color: 'red', position: 1, is_default: false, is_epic: false },
]

describe('issue types', () => {
  it('renders the icon in the type colour with its name as title', () => {
    const { container } = renderWithProviders(<TypeIcon type={TYPES[1]} />)
    const el = container.querySelector('.type-icon')
    expect(el?.classList.contains('lc-red')).toBe(true)
    expect(el?.getAttribute('title')).toBe('Bug')
    expect(el?.querySelector('svg')).toBeTruthy()
  })
  it('picks a type or none', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    renderWithProviders(<TypePicker types={TYPES} value={1} onChange={onChange} />)
    expect(screen.getByRole('button', { name: 'Type' }).textContent).toContain('Task')
    await user.click(screen.getByRole('button', { name: 'Type' }))
    await user.click(screen.getByRole('option', { name: 'Bug' }))
    expect(onChange).toHaveBeenLastCalledWith(2)
    await user.click(screen.getByRole('button', { name: 'Type' }))
    await user.click(screen.getByRole('option', { name: 'No type' }))
    expect(onChange).toHaveBeenLastCalledWith(null)
  })
})
