// @vitest-environment jsdom
import { fireEvent, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Route, Routes } from 'react-router'
import type { Issue, IssueType, ProjectData } from '../../api'
import { issue, projectData } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import BacklogRoute from './BacklogPage'

const type = (p: Partial<IssueType>): IssueType => ({ id: 1, project_id: 1, name: 'Task', icon: 'task', color: 'blue', position: 0, is_default: false, is_epic: false, ...p })
const TYPES = [type({ id: 1, is_default: true }), type({ id: 7, name: 'Epic', icon: 'epic', color: 'purple', is_epic: true })]

const EPIC = issue({ id: 10, number: 10, key: 'WEB-10', title: 'Checkout relaunch', type_id: 7, rank: 10 })
const PARENT = issue({ id: 1, number: 1, key: 'WEB-1', title: 'Payment page', type_id: 1, epic_id: 10, epic_key: 'WEB-10', subtask_count: 1, rank: 1 })
const SUB = issue({ id: 2, number: 2, key: 'WEB-2', title: 'Card form', type_id: 1, parent_id: 1, parent_key: 'WEB-1', rank: 2 })
const OTHER = issue({ id: 3, number: 3, key: 'WEB-3', title: 'Imprint', type_id: 1, rank: 3 })

function setup({ data = projectData({ issue_types: TYPES }), issues = [EPIC, PARENT, SUB, OTHER] }: { data?: ProjectData; issues?: Issue[] } = {}) {
  const f = mockFetch({
    'GET /api/projects/WEB': data,
    'GET /api/projects/WEB/issues': issues,
    'GET /api/projects/WEB/links': [],
  })
  vi.stubGlobal('fetch', f.fn)
  return renderWithProviders(<Routes><Route path="/p/:key/backlog" element={<BacklogRoute />} /></Routes>, { route: '/p/WEB/backlog' })
}

const rowTitles = (c: HTMLElement) => [...c.querySelectorAll('.bl-row .bl-title')].map((x) => x.textContent)

beforeEach(() => {
  vi.stubGlobal('EventSource', class { onmessage = null; close() {} })
  sessionStorage.clear()
  localStorage.clear()
})
afterEach(() => vi.unstubAllGlobals())

describe('backlog with epics', () => {
  it('hides epics unless shown, and tags issues with their epic', async () => {
    const { container } = setup()
    await screen.findByText('Payment page')
    expect(rowTitles(container)).toEqual(['Payment page', 'Imprint'])
    expect(container.querySelector('.bl-row .epic-chip')?.textContent).toBe('Checkout relaunch')
    // title and epic share one box: on phones it stacks them instead of squeezing the title
    expect(container.querySelector('.bl-row .bl-main .bl-title + .epic-chip')).not.toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'More' }))
    fireEvent.click(screen.getByRole('option', { name: /Show epics/ }))
    expect(rowTitles(container)).toEqual(['Payment page', 'Imprint', 'Checkout relaunch'])
  })

  it('names the section toggle and the quick-add field for screen readers', async () => {
    setup()
    await screen.findByText('Payment page')
    const toggle = screen.getByRole('button', { name: 'Expand or collapse section' })
    expect(toggle.getAttribute('aria-expanded')).toBe('true')
    expect(screen.getByRole('textbox', { name: 'Type a title, press Enter to create' })).not.toBeNull()
    fireEvent.click(toggle)
    expect(toggle.getAttribute('aria-expanded')).toBe('false')
  })

  it('"Show epics" and the epic filter do not unfold every subtask', async () => {
    const { container } = setup()
    await screen.findByText('Payment page')
    fireEvent.click(screen.getByRole('button', { name: 'More' }))
    fireEvent.click(screen.getByRole('option', { name: /Show epics/ }))
    expect(rowTitles(container)).not.toContain('Card form')
    fireEvent.click(screen.getByRole('button', { name: 'Epic' }))
    fireEvent.click(screen.getByRole('option', { name: /Checkout relaunch/ }))
    // with "Show epics" the chosen epic is listed with its issues
    expect(rowTitles(container)).toEqual(['Payment page', 'Checkout relaunch'])
  })

  it('finds subtasks by their parent’s epic together with another filter', async () => {
    const { container } = setup()
    await screen.findByText('Payment page')
    fireEvent.click(screen.getByRole('button', { name: 'Epic' }))
    fireEvent.click(screen.getByRole('option', { name: /Checkout relaunch/ }))
    fireEvent.change(container.querySelector('[data-filter-input]')!, { target: { value: 'card' } })
    // the parent is listed for its subtask, which shows although the parent is collapsed
    expect(rowTitles(container)).toEqual(['Payment page', 'Card form'])
    fireEvent.click(screen.getByRole('button', { name: 'Epic' }))
    fireEvent.click(screen.getByRole('option', { name: 'Without epic' }))
    expect(rowTitles(container)).toEqual([])
  })

  it('drops a saved filter for an epic that no longer exists', async () => {
    sessionStorage.setItem('filter:backlog:WEB', JSON.stringify({ epic: '99' }))
    const { container } = setup()
    await screen.findByText('Payment page')
    expect(rowTitles(container)).toEqual(['Payment page', 'Imprint'])
    expect(screen.getByRole('button', { name: 'Epic' }).textContent).toContain('Epic: All')
    expect(JSON.parse(sessionStorage.getItem('filter:backlog:WEB')!).epic).toBe('all')
  })
})
