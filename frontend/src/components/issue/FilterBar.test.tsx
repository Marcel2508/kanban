// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import { emptyFilter, type Filter } from '../../lib/filters'
import { member, version } from '../../test/fixtures'
import { renderWithProviders } from '../../test/render'
import { FilterBar } from './FilterBar'

const members = [member({ user_id: 1, name: 'Anna Admin' }), member({ user_id: 2, name: 'Ben Builder' }), member({ user_id: 3, name: 'Old Hand', is_active: false })]
const versions = [version({ id: 5, name: '2.0' })]

let current: Filter = emptyFilter
function Harness() {
  const [f, setF] = useState<Filter>(emptyFilter)
  current = f
  return <FilterBar filter={f} onChange={setF} members={members} versions={versions} shown={1} total={4} />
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
})
