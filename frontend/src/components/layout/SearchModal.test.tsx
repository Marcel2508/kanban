// @vitest-environment jsdom
import { fireEvent, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { SearchHit } from '../../api'
import { issue } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import { SearchModal } from './SearchModal'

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
    const first = (await screen.findByText('Refund button')).closest('button')!
    expect(first.querySelector('.type-icon')?.getAttribute('title')).toBe('Bug')
    expect(first.textContent).toContain('In Progress')
    expect(first.textContent).toContain('Bug · Website · ⚡ Payments')
    expect(first.querySelector('.avatar')?.getAttribute('title')).toBe('Mia Meyer')
    const second = screen.getByText('Copy').closest('button')!
    expect(second.className).toContain('done')
    expect(second.querySelector('.search-snippet')?.textContent).toBe('… the refund wording …')
    expect(second.querySelector('.avatar')).toBeNull()
  })
})
