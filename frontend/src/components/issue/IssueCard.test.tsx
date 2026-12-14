// @vitest-environment jsdom
import { fireEvent, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Label } from '../../api'
import { issue, member, version } from '../../test/fixtures'
import { renderWithProviders } from '../../test/render'
import { IssueCard } from './IssueCard'

afterEach(() => vi.unstubAllGlobals())

describe('IssueCard', () => {
  const members = [member({ user_id: 2, name: 'Ben Builder' })]

  it('shows key, title, priority, assignee and meta chips', () => {
    const { container } = renderWithProviders(
      <IssueCard
        issue={issue({ key: 'WEB-7', title: 'Fix login', priority: 'high', assignee_id: 2, estimate: 5, version_id: 9, subtask_count: 3, subtask_done: 1, comment_count: 2, attachment_count: 4, parent_key: 'WEB-1' })}
        members={members}
        versions={[version({ id: 9, name: '1.2' })]}
        estimation="points"
        onOpen={() => {}}
      />,
    )
    const card = container.querySelector('.card')!
    expect(card.className).toContain('prio-high')
    expect(screen.getByText('WEB-7')).toBeTruthy()
    expect(screen.getByText('Fix login').className).toBe('card-title')
    expect(screen.getByTitle('High')).toBeTruthy()
    expect(screen.getByTitle('Ben Builder').textContent).toBe('BB')
    expect(screen.getByText('5 SP')).toBeTruthy()
    expect(screen.getByTitle('1.2')).toBeTruthy()
    expect(screen.getByTitle('1/3 subtasks')).toBeTruthy()
    expect(card.querySelector('.parent-ref')?.textContent).toBe('WEB-1')
    expect([...card.querySelectorAll('.meta-ico')].map((e) => e.textContent?.trim())).toEqual(['2', '4'])
  })
  it('tags the card with its epic (full title on hover, cut off in the tag)', () => {
    const epic = issue({ id: 10, key: 'WEB-10', type_id: 7, title: 'A very long epic title that does not fit on a card' })
    const types = [{ id: 7, project_id: 1, name: 'Epic', icon: 'epic' as const, color: 'purple' as const, position: 0, is_default: false, is_epic: true }]
    const { container } = renderWithProviders(<IssueCard issue={issue({ epic_id: 10 })} members={members} types={types} epic={epic} onOpen={() => {}} />)
    const chip = container.querySelector('.card-epic .epic-chip')!
    expect(chip.getAttribute('title')).toBe('WEB-10 · A very long epic title that does not fit on a card')
    expect(chip.querySelector('.epic-chip-label')?.textContent).toBe(epic.title)
    expect(chip.querySelector('.type-icon')).toBeTruthy()
  })
  it('hides empty meta and the estimate when estimation is off', () => {
    const { container } = renderWithProviders(<IssueCard issue={issue({ estimate: 3 })} members={[]} onOpen={() => {}} />)
    expect(container.querySelector('.est-chip')).toBeNull()
    expect(container.querySelector('.meta-ico')).toBeNull()
    expect(container.querySelector('.parent-ref')).toBeNull()
  })
  it('marks blocked cards and opens on click', async () => {
    const user = userEvent.setup()
    const onOpen = vi.fn()
    const { container } = renderWithProviders(<IssueCard issue={issue({ title: 'Blocked one' })} members={[]} blockedBy={['WEB-2']} onOpen={onOpen} />)
    expect(container.querySelector('.card')?.className).toContain('card-blocked')
    await user.click(screen.getByText('Blocked one'))
    expect(onOpen).toHaveBeenCalledTimes(1)
  })
  it('shows label chips and leaves out the row when the labels were deleted', () => {
    const labels: Label[] = [{ id: 1, project_id: 1, name: 'Bug', color: 'red' }]
    const { container, unmount } = renderWithProviders(<IssueCard issue={issue({ label_ids: [1] })} members={[]} labels={labels} onOpen={() => {}} />)
    expect(container.querySelector('.card-labels')?.textContent).toBe('Bug')
    unmount()
    const stale = renderWithProviders(<IssueCard issue={issue({ label_ids: [42] })} members={[]} labels={labels} onOpen={() => {}} />)
    expect(stale.container.querySelector('.card-labels')).toBeNull()
  })

  it('opens on click; ⌘/Ctrl-click and the middle button open a new tab instead', () => {
    const win = vi.fn()
    vi.stubGlobal('open', win)
    const onOpen = vi.fn()
    const { container } = renderWithProviders(<IssueCard issue={issue({ key: 'WEB-7' })} members={members} onOpen={onOpen} />)
    const card = container.querySelector('.card')!
    fireEvent.click(card)
    expect(onOpen).toHaveBeenCalledTimes(1)
    fireEvent.click(card, { metaKey: true })
    fireEvent.click(card, { ctrlKey: true })
    fireEvent(card, new MouseEvent('auxclick', { bubbles: true, button: 1 }))
    expect(onOpen).toHaveBeenCalledTimes(1)
    expect(win).toHaveBeenCalledTimes(3)
    expect(win).toHaveBeenCalledWith('/i/WEB-7?full=1', '_blank', 'noopener')
  })
})
