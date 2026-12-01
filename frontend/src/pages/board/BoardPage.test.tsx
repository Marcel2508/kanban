// @vitest-environment jsdom
import { fireEvent, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Route, Routes } from 'react-router'
import type { IssueType, ProjectData } from '../../api'
import { issue, project, projectData, sprint } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import BoardRoute from './BoardPage'

const type = (p: Partial<IssueType>): IssueType => ({ id: 1, project_id: 1, name: 'Task', icon: 'task', color: 'blue', position: 0, is_default: false, is_epic: false, ...p })
const TYPES = [type({ id: 1, is_default: true }), type({ id: 7, name: 'Epic', icon: 'epic', color: 'purple', is_epic: true })]

const EPIC = issue({ id: 10, number: 10, key: 'WEB-10', title: 'Checkout relaunch', type_id: 7, rank: 10 })
const PARENT = issue({ id: 1, number: 1, key: 'WEB-1', title: 'Payment page', type_id: 1, epic_id: 10, epic_key: 'WEB-10', subtask_count: 1, rank: 1, sprint_id: 1 })
const SUB = issue({ id: 2, number: 2, key: 'WEB-2', title: 'Card form', type_id: 1, parent_id: 1, parent_key: 'WEB-1', rank: 2, sprint_id: 1 })
const OTHER = issue({ id: 3, number: 3, key: 'WEB-3', title: 'Imprint', type_id: 1, rank: 3, sprint_id: 1 })

function setup(data: ProjectData) {
  vi.stubGlobal('fetch', mockFetch({
    'GET /api/projects/WEB': data,
    'GET /api/projects/WEB/issues': [EPIC, PARENT, SUB, OTHER],
    'GET /api/projects/WEB/links': [],
  }).fn)
  return renderWithProviders(<Routes><Route path="/p/:key/board" element={<BoardRoute />} /></Routes>, { route: '/p/WEB/board' })
}

const cardTitles = (c: HTMLElement) => [...c.querySelectorAll('.card .card-title')].map((x) => x.textContent)

beforeEach(() => {
  vi.stubGlobal('EventSource', class { onmessage = null; close() {} })
  sessionStorage.clear()
})
afterEach(() => vi.unstubAllGlobals())

describe('board with epics', () => {
  it('hides epics unless shown; cards (subtasks too) carry their epic; the epic filter follows the parent', async () => {
    const { container } = setup(projectData({ project: project({ use_sprints: false }), issue_types: TYPES }))
    await screen.findByText('Payment page')
    expect(cardTitles(container)).toEqual(['Payment page', 'Card form', 'Imprint'])
    expect([...container.querySelectorAll('.card .epic-chip')].map((x) => x.textContent)).toEqual(['Checkout relaunch', 'Checkout relaunch'])
    fireEvent.click(screen.getByRole('button', { name: 'Epic' }))
    fireEvent.click(screen.getByRole('option', { name: /Checkout relaunch/ }))
    expect(cardTitles(container)).toEqual(['Payment page', 'Card form'])
    fireEvent.click(screen.getByRole('button', { name: 'More' }))
    fireEvent.click(screen.getByRole('option', { name: /Show epics/ }))
    expect(cardTitles(container)).toContain('Checkout relaunch')
  })

  it('a sprint board never lists epics', async () => {
    const { container } = setup(projectData({ issue_types: TYPES, sprints: [sprint({ id: 1, state: 'active' })] }))
    await screen.findByText('Payment page')
    expect(cardTitles(container)).not.toContain('Checkout relaunch')
    fireEvent.click(screen.getByRole('button', { name: 'More' }))
    expect(screen.queryByRole('option', { name: /Show epics/ })).toBeNull()
  })
})
