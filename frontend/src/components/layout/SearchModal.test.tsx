// @vitest-environment jsdom
import { fireEvent, screen } from '@testing-library/react'
import { useLocation } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { SearchHit } from '../../api'
import { issue } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import { MAX_QUERY, SearchModal } from './SearchModal'

function Where() {
  const l = useLocation()
  return <div data-testid="where" data-state={JSON.stringify(l.state)}>{l.pathname + l.search}</div>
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
    expect(first.getAttribute('aria-label')).toBe('WEB-1 Refund button, In Progress, Bug, Medium, Mia Meyer, Epic: Payments')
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
    // pushed like any panel, so closing it goes back instead of leaving a dead history entry
    expect(screen.getByTestId('where').dataset.state).toBe('{"panel":1}')
    expect(onClose).toHaveBeenCalled()
    fireEvent.click(screen.getAllByRole('option')[1]!) // another project: via /i/KEY
    expect(screen.getByTestId('where').textContent).toBe('/i/OPS-4')
  })

  it('opens a hit in a new tab with ⌘/Ctrl or the middle button and stays open', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'GET /api/search?q=refund': [hit({ id: 1, key: 'WEB-1', title: 'Refund button' })] }).fn)
    const win = vi.fn()
    vi.stubGlobal('open', win)
    const onClose = vi.fn()
    renderWithProviders(<><SearchModal onClose={onClose} /><Where /></>, { route: '/p/WEB/board' })
    fireEvent.change(screen.getByPlaceholderText(/Search/), { target: { value: 'refund' } })
    const option = (await screen.findByText(/button/)).closest('button')!
    fireEvent.click(option, { metaKey: true })
    fireEvent(option, new MouseEvent('auxclick', { bubbles: true, button: 1 }))
    expect(win).toHaveBeenCalledTimes(2)
    expect(win).toHaveBeenCalledWith('/i/WEB-1?full=1', '_blank', 'noopener')
    expect(onClose).not.toHaveBeenCalled()
    expect(screen.getByTestId('where').textContent).toBe('/p/WEB/board')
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

  it('keeps a selection when the arrow keys come before the hits', async () => {
    const f = mockFetch({ 'GET /api/search?q=refund': [hit({ id: 1, key: 'WEB-1', title: 'Refund button' })] })
    vi.stubGlobal('fetch', f.fn)
    const onClose = vi.fn()
    renderWithProviders(<><SearchModal onClose={onClose} /><Where /></>, { route: '/p/WEB/board' })
    const input = screen.getByRole('combobox')
    fireEvent.change(input, { target: { value: 'refund' } })
    fireEvent.keyDown(input, { key: 'ArrowDown' }) // no hits yet
    fireEvent.keyDown(input, { key: 'ArrowUp' })
    fireEvent.keyDown(input, { key: 'ArrowDown' })
    await screen.findByText(/button/)
    expect(screen.getByRole('option').getAttribute('aria-selected')).toBe('true')
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(screen.getByTestId('where').textContent).toBe('/p/WEB/board?issue=WEB-1')
  })

  it('never sends a query longer than the API accepts (200 characters)', async () => {
    const long = 'a'.repeat(MAX_QUERY)
    const f = mockFetch({ [`GET /api/search?q=${long}`]: [hit({ id: 1, key: 'WEB-1', title: 'Hit' })] })
    vi.stubGlobal('fetch', f.fn)
    renderWithProviders(<SearchModal onClose={() => {}} />)
    const input = screen.getByRole('combobox') as HTMLInputElement
    expect(input.maxLength).toBe(200)
    fireEvent.change(input, { target: { value: long + 'bbbbb' } }) // e.g. pasted
    expect(input.value).toBe(long)
    await screen.findByText('Hit')
    expect(f.calls.filter((c) => c.url.includes('/api/search')).map((c) => c.url)).toEqual([`/api/search?q=${long}`])
  })

  it('highlights every match, also where lower-casing changes the length; says when nothing matched', async () => {
    const f = mockFetch({
      'GET /api/search?q=ab': [hit({ id: 1, key: 'WEB-1', title: 'ab AB-abc xab äab' }), hit({ id: 2, key: 'WEB-2', title: 'İstanbul ab' })],
      'GET /api/search?q=%2312': [hit({ id: 3, key: 'WEB-3', title: 'Fix x#12 and #12' })],
      'GET /api/search?q=zz': [],
    })
    vi.stubGlobal('fetch', f.fn)
    renderWithProviders(<SearchModal onClose={() => {}} />)
    const input = screen.getByRole('combobox')
    fireEvent.change(input, { target: { value: 'ab' } })
    const first = (await screen.findAllByRole('option'))[0]!.querySelector('.search-title')!
    // word starts only, like the search: not inside "xab" or "äab"
    expect([...first.querySelectorAll('mark')].map((m) => m.textContent)).toEqual(['ab', 'AB', 'ab'])
    expect(first.textContent).toBe('ab AB-abc xab äab')
    // "İ".toLowerCase() has two characters: no misplaced marks, the text stays intact
    expect(screen.getByText('İstanbul ab').querySelector('mark')).toBeNull()
    // a query starting with punctuation matches anywhere
    fireEvent.change(input, { target: { value: '#12' } })
    expect([...(await screen.findByText(/^Fix/)).querySelectorAll('mark')].map((m) => m.textContent)).toEqual(['#12', '#12'])
    fireEvent.change(input, { target: { value: 'zz' } })
    expect((await screen.findByRole('status')).textContent).toBe('No results')
    expect(screen.queryByRole('listbox')).toBeNull() // a listbox may only hold options
  })
})
