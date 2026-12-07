// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import { emptyFilter, type Filter } from '../../lib/filters'
import type { IssueType } from '../../api'
import { issue, member, version } from '../../test/fixtures'
import { renderWithProviders } from '../../test/render'
import { FilterBar } from './FilterBar'

const members = [member({ user_id: 1, name: 'Anna Admin' }), member({ user_id: 2, name: 'Ben Builder' }), member({ user_id: 3, name: 'Old Hand', is_active: false })]
const versions = [version({ id: 5, name: '2.0' })]

const TASK: IssueType = { id: 1, project_id: 1, name: 'Task', icon: 'task', color: 'blue', position: 0, is_default: true, is_epic: false }
const EPIC: IssueType = { ...TASK, id: 7, name: 'Epic', icon: 'epic', is_default: false, is_epic: true }
const epics = [issue({ id: 10, key: 'WEB-10', title: 'Checkout', type_id: 7 })]

let current: Filter = emptyFilter
function Harness({ types = [], canShowEpics, epicsByDefault }: { types?: IssueType[]; canShowEpics?: boolean; epicsByDefault?: boolean }) {
  const [f, setF] = useState<Filter>(emptyFilter)
  current = f
  return <FilterBar filter={f} onChange={setF} members={members} versions={versions} types={types} epics={types.length ? epics : []} canShowEpics={canShowEpics} epicsByDefault={epicsByDefault} shown={1} total={4} />
}

describe('FilterBar', () => {
  it('filters by text; Escape clears the text and leaves the field', async () => {
    const user = userEvent.setup()
    renderWithProviders(<Harness />)
    const input = screen.getByRole('textbox', { name: 'Filter …' })
    await user.type(input, 'login')
    expect(current.text).toBe('login')
    expect(screen.getByText('1 of 4')).toBeTruthy()
    await user.keyboard('{Escape}')
    expect(current.text).toBe('')
    expect(document.activeElement).not.toBe(input)
    expect(screen.queryByText('1 of 4')).toBeNull()
  })
  it('avatar buttons toggle the assignee (active members only)', async () => {
    const user = userEvent.setup()
    renderWithProviders(<Harness />)
    expect(screen.queryByRole('button', { name: 'Old Hand' })).toBeNull()
    const ben = screen.getByRole('button', { name: 'Ben Builder' })
    await user.click(ben)
    expect(current.assignee).toBe('2')
    expect(ben.getAttribute('aria-pressed')).toBe('true')
    await user.click(ben)
    expect(current.assignee).toBe('all')
  })
  it('priority and version pickers, and reset', async () => {
    const user = userEvent.setup()
    renderWithProviders(<Harness />)
    await user.click(screen.getByRole('button', { name: 'Priority' }))
    await user.click(screen.getByRole('option', { name: 'High' }))
    expect(current.priority).toBe('high')
    await user.click(screen.getByRole('button', { name: 'Version' }))
    await user.click(screen.getByRole('option', { name: '2.0' }))
    expect(current.version).toBe('5')
    await user.click(screen.getByRole('button', { name: 'Reset' }))
    expect(current).toEqual(emptyFilter)
  })
  it('epic filter and "Show epics" only with an epic type', async () => {
    const user = userEvent.setup()
    const { unmount } = renderWithProviders(<Harness types={[TASK]} />)
    expect(screen.queryByRole('button', { name: 'Epic' })).toBeNull()
    await user.click(screen.getByRole('button', { name: 'More' }))
    expect(screen.queryByRole('option', { name: /Show epics/ })).toBeNull()
    unmount()
    renderWithProviders(<Harness types={[TASK, EPIC]} />)
    await user.click(screen.getByRole('button', { name: 'Epic' }))
    await user.click(screen.getByRole('option', { name: 'Without epic' }))
    expect(current.epic).toBe('none')
    await user.click(screen.getByRole('button', { name: 'Epic' }))
    await user.click(screen.getByRole('option', { name: /Checkout/ }))
    expect(current.epic).toBe('10')
    expect(screen.getByRole('button', { name: 'Epic' }).textContent).toContain('Checkout')
    // "Show epics" is a toggle next to the other "more" choices
    await user.click(screen.getByRole('button', { name: 'More' }))
    await user.click(screen.getByRole('option', { name: /Show epics/ }))
    expect(current).toMatchObject({ showEpics: true, more: 'all' })
    await user.click(screen.getByRole('button', { name: 'More' }))
    await user.click(screen.getByRole('option', { name: /Show epics/ }))
    // back to the board's default (hidden): no trace in the filter
    expect(current.showEpics).toBeUndefined()
  })
  it('support boards show epics by default; hiding them is the filter', async () => {
    const user = userEvent.setup()
    renderWithProviders(<Harness types={[TASK, EPIC]} epicsByDefault />)
    await user.click(screen.getByRole('button', { name: 'More' }))
    expect(screen.getByRole('option', { name: /Show epics/ }).textContent).toContain('✓')
    await user.click(screen.getByRole('option', { name: /Show epics/ }))
    expect(current.showEpics).toBe(false)
    await user.click(screen.getByRole('button', { name: 'More' }))
    await user.click(screen.getByRole('option', { name: /Show epics/ }))
    expect(current.showEpics).toBeUndefined()
  })
  it('no "Show epics" on a sprint board', async () => {
    const user = userEvent.setup()
    renderWithProviders(<Harness types={[TASK, EPIC]} canShowEpics={false} />)
    expect(screen.getByRole('button', { name: 'Epic' })).toBeTruthy()
    await user.click(screen.getByRole('button', { name: 'More' }))
    expect(screen.queryByRole('option', { name: /Show epics/ })).toBeNull()
  })
})
