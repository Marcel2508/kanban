// @vitest-environment jsdom
import { fireEvent, screen } from '@testing-library/react'
import { useLocation } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { SearchHit } from '../../api'
import { issue } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import { SearchModal } from './SearchModal'

function Where() {
  const l = useLocation()
  return <div data-testid="where">{l.pathname + l.search}</div>
}

const hit = (p: Partial<SearchHit>): SearchHit => ({
  ...issue(p), project_name: 'Website', status: 'To Do', status_tone: 'todo', type_name: null, type_icon: null, type_color: null,
  is_epic: false, assignee_name: null, epic_title: null, ...p,
})

afterEach(() => vi.unstubAllGlobals())

describe('search dialog', () => {
  it('shows type, status, assignee, epic and the matching part of the description', async () => {
    const f = mockFetch({
      'GET /api/search?q=refund': [
        hit({ id: 1, key: 'WEB-1', title: 'Refund button', type_name: 'Bug', type_icon: 'bug', type_color: 'red', status: 'In Progress',
          status_tone: 'active', assignee_id: 3, assignee_name: 'Mia Meyer', epic_title: 'Payments' }),
        hit({ id: 2, key: 'WEB-2', title: 'Copy', status: 'Done', status_tone: 'done', snippet: '… the refund wording …' }),
      ],
    })
    vi.stubGlobal('fetch', f.fn)
    renderWithProviders(<SearchModal onClose={() => {}} />)
    fireEvent.change(screen.getByPlaceholderText(/Search/), { target: { value: 'refund' } })
    const first = (await screen.findByText(/button/)).closest('button')!
    expect(first.querySelector('.type-icon')?.getAttribute('title')).toBe('Bug')
    expect(first.textContent).toContain('In Progress')
    expect(first.querySelector('.search-meta')?.textContent).toBe('WEB-1⚡ Payments') // key + epic; one project: no project name
    expect(first.querySelector('.search-title mark')?.textContent).toBe('Refund')
    expect(first.querySelector('.search-snippet')).toBeNull()
    expect(first.querySelector('.avatar')?.getAttribute('title')).toBe('Mia Meyer')
    // the icons (type, status, priority, assignee) are spelled out for screen readers
    expect(first.getAttribute('role')).toBe('option')
    expect(first.getAttribute('aria-label')).toBe('WEB-1 Refund button, In Progress, Bug, Medium, Mia Meyer, ⚡ Payments')
    const second = screen.getByText('Copy').closest('button')!
    expect(second.className).toContain('done')
    expect(second.querySelector('.search-meta')?.textContent).toBe('WEB-2')
    expect(second.querySelector('.search-snippet')?.textContent).toBe('… the refund wording …') // own line
    expect(second.querySelector('.search-snippet mark')?.textContent).toBe('refund')
    expect(second.querySelector('.avatar')).toBeNull()
    expect(second.getAttribute('aria-label')).toContain('Unassigned')
  })

  it('names the project when the hits come from several projects; opens a hit over the current page', async () => {
    const f = mockFetch({
      'GET /api/search?q=refund': [
        hit({ id: 1, key: 'WEB-1', title: 'Refund button', type_name: 'Bug' }),
        hit({ id: 2, project_id: 2, key: 'OPS-4', title: 'Refund job', project_name: 'Operations' }),
      ],
    })
    vi.stubGlobal('fetch', f.fn)
    const onClose = vi.fn()
    renderWithProviders(<><SearchModal onClose={onClose} /><Where /></>, { route: '/p/WEB/backlog?q=x' })
    fireEvent.change(screen.getByPlaceholderText(/Search/), { target: { value: 'refund' } })
    const first = (await screen.findByText(/button/)).closest('button')!
    expect(first.querySelector('.search-project')?.textContent).toBe('Website')
    fireEvent.click(first)
    expect(screen.getByTestId('where').textContent).toBe('/p/WEB/backlog?q=x&issue=WEB-1')
    expect(onClose).toHaveBeenCalled()
  })

  it('moves the selection with the arrow keys (combobox + listbox), opens it with Enter, closes on Escape', async () => {
    const f = mockFetch({
      'GET /api/search?q=refund': [hit({ id: 1, key: 'WEB-1', title: 'Refund button' }), hit({ id: 2, key: 'WEB-2', title: 'Refund job' })],
    })
    vi.stubGlobal('fetch', f.fn)
    const onClose = vi.fn()
    renderWithProviders(<><SearchModal onClose={onClose} /><Where /></>, { route: '/p/WEB/board' })
    const input = screen.getByRole('combobox')
    fireEvent.change(input, { target: { value: 'refund' } })
    await screen.findByText(/button/)
    const options = screen.getAllByRole('option')
    expect(options.map((o) => o.getAttribute('aria-selected'))).toEqual(['true', 'false'])
    expect(input.getAttribute('aria-activedescendant')).toBe(options[0].id)
    expect(options[0].tabIndex).toBe(-1) // focus stays in the field
    fireEvent.keyDown(input, { key: 'ArrowDown' })
    expect(options[1].getAttribute('aria-selected')).toBe('true')
    expect(input.getAttribute('aria-activedescendant')).toBe(options[1].id)
    fireEvent.keyDown(input, { key: 'ArrowDown' }) // stays on the last hit
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(screen.getByTestId('where').textContent).toBe('/p/WEB/board?issue=WEB-2')
    expect(onClose).toHaveBeenCalledTimes(1)
    fireEvent.keyDown(input, { key: 'Escape' })
    expect(onClose).toHaveBeenCalledTimes(2)
  })
})
