// @vitest-environment jsdom
import { act, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { qk, type IssueType, type Label, type Role } from '../../api'
import { issue, project, projectData } from '../../test/fixtures'
import { mockFetch, renderWithProviders, testQueryClient } from '../../test/render'
import { NameInput } from './fields'
import { LabelsTab } from './LabelsTab'
import { TypesTab } from './TypesTab'

const LABELS: Label[] = [{ id: 1, project_id: 1, name: 'Bug', color: 'red' }]
const TYPES: IssueType[] = [{ id: 1, project_id: 1, name: 'Task', icon: 'task', color: 'blue', position: 0, is_default: true, is_epic: false }]

afterEach(() => vi.unstubAllGlobals())

const renderTab = (tab: 'labels' | 'types', role: Role) => {
  const client = testQueryClient()
  client.setQueryData(qk.issuesWithClosed('WEB'),[issue({ label_ids: [1], type_id: 1 })])
  const data = projectData({ project: project({ role }), labels: LABELS, issue_types: TYPES })
  return renderWithProviders(tab === 'labels' ? <LabelsTab data={data} /> : <TypesTab data={data} />, { client })
}

describe('labels and types settings: permissions', () => {
  it('viewers see labels read-only', () => {
    renderTab('labels', 'viewer')
    expect(screen.getByRole('textbox', { name: 'Label name' })).toHaveProperty('disabled', true)
    expect(screen.queryByRole('button', { name: 'Add label' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Delete' })).toBeNull()
    expect(screen.getByText('1 issue')).toBeTruthy()
  })
  it('members edit and add labels but only owners delete them', () => {
    renderTab('labels', 'member')
    expect(screen.getAllByRole('textbox', { name: 'Label name' })[0]).toHaveProperty('disabled', false)
    expect(screen.getByRole('button', { name: 'Add label' })).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Delete' })).toBeNull()
  })
  it('owners can delete labels', () => {
    renderTab('labels', 'owner')
    expect(screen.getByRole('button', { name: 'Delete' })).toBeTruthy()
  })
  it('issue types are managed by owners only', () => {
    const { unmount } = renderTab('types', 'member')
    expect(screen.getByRole('textbox', { name: 'Type name' })).toHaveProperty('disabled', true)
    expect(screen.queryByRole('button', { name: 'Add type' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Delete' })).toBeNull()
    unmount()
    renderTab('types', 'owner')
    expect(screen.getByRole('button', { name: 'Add type' })).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Delete' })).toBeTruthy()
  })
  it('deleting a label refreshes cached issue details too', async () => {
    const f = mockFetch({ 'DELETE /api/labels/1': () => new Response(null, { status: 204 }) })
    vi.stubGlobal('fetch', f.fn)
    vi.stubGlobal('confirm', () => true) // confirmDialog without a DialogHost
    const user = userEvent.setup()
    const { client } = renderTab('labels', 'owner')
    client.setQueryData(qk.issue('WEB-1'), { key: 'WEB-1', label_ids: [1] })
    await user.click(screen.getByRole('button', { name: 'Delete' }))
    await vi.waitFor(() => expect(client.getQueryState(qk.issue('WEB-1'))?.isInvalidated).toBe(true))
    expect(f.calls.some((c) => c.method === 'DELETE' && c.url === '/api/labels/1')).toBe(true)
  })
})

describe('NameInput', () => {
  it('saves the trimmed name on Enter and reverts empty or unchanged input', async () => {
    const user = userEvent.setup()
    const onSave = vi.fn()
    renderWithProviders(<NameInput value="Bug" ariaLabel="Name" onSave={onSave} preview={(d) => <span data-testid="pv">{d}</span>} />)
    const input = screen.getByRole('textbox', { name: 'Name' }) as HTMLInputElement
    await user.clear(input)
    expect(screen.getByTestId('pv').textContent).toBe('Bug')
    await user.type(input, '  Defect {Enter}')
    expect(onSave).toHaveBeenLastCalledWith('Defect')
    onSave.mockClear()
    await user.clear(input)
    await user.type(input, 'Bug {Enter}')
    expect(onSave).not.toHaveBeenCalled()
    await user.clear(input)
    act(() => input.blur())
    expect(onSave).not.toHaveBeenCalled()
    expect(input.value).toBe('Bug')
  })
})
