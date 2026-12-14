// @vitest-environment jsdom
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { qk, type IssueDetail, type IssuePatch, type IssueType } from '../../api'
import { TypesTab } from '../../pages/project-settings/TypesTab'
import { issue, issueDetail, lane, project, projectData, sprint, version } from '../../test/fixtures'
import { mockFetch, renderWithProviders, testQueryClient } from '../../test/render'
import { activityText } from './activity'
import { EpicChildren } from './EpicChildren'
import { PropertyList, QuickProperties } from './PanelProperties'
import { useIssueActions } from './useIssueActions'
import CreateIssueModal from '../issue/CreateIssueModal'
import { DialogHost } from '../Dialog'
import { makeT } from '../../i18n'
import { pickDate } from '../../test/datePicker'
import { dragOver, dropOnto } from '../../test/panelDrop'
import { endPanelDrag } from '../../features/panel-drop/panelDrop'
import { Toaster } from '../ui'

const type = (p: Partial<IssueType>): IssueType => ({ id: 1, project_id: 1, name: 'Task', icon: 'task', color: 'blue', position: 0, is_default: false, is_epic: false, ...p })
const TASK = type({ id: 1, is_default: true })
const EPIC = type({ id: 7, name: 'Epic', icon: 'epic', color: 'purple', is_epic: true })
const LANES = [lane({ id: 1, name: 'To do' }), lane({ id: 2, name: 'Doing', position: 1 }), lane({ id: 3, name: 'Done', position: 2, is_done: true })]

let fetchMock: ReturnType<typeof mockFetch>
beforeEach(() => {
  fetchMock = mockFetch({
    'PATCH /api/issues/WEB-2': issueDetail({ key: 'WEB-2' }),
    'PATCH /api/issues/WEB-10': issueDetail({ key: 'WEB-10' }),
    'POST /api/projects/WEB/issues': issue({ key: 'WEB-30' }),
    'PATCH /api/issue-types/7': EPIC,
    'GET /api/projects/WEB/links': [],
  })
  vi.stubGlobal('fetch', fetchMock.fn)
  vi.stubGlobal('confirm', () => true) // confirmDialog without a DialogHost
})
afterEach(() => vi.unstubAllGlobals())

const body = (method: string, url: string) => {
  const c = fetchMock.calls.find((x) => x.method === method && x.url === url)
  return c ? JSON.parse(String(c.init?.body)) : undefined
}

describe('epic panel', () => {
  const data = projectData({ issue_types: [TASK, EPIC], lanes: LANES })
  const epic = issueDetail({
    id: 10, key: 'WEB-10', type_id: 7, title: 'Checkout', child_count: 3, child_done: 1, start_date: '2027-01-10', target_date: '2027-03-31',
    children: [
      issue({ id: 2, key: 'WEB-2', title: 'PayPal', lane_id: 3, epic_id: 10, estimate: 3 }),
      issue({ id: 3, key: 'WEB-3', title: 'Webhook', lane_id: 2, epic_id: 10, estimate: 5 }),
      issue({ id: 4, key: 'WEB-4', title: 'Invoice', lane_id: 1, epic_id: 10 }),
    ],
  })

  it('lists the epic’s issues with progress and lets them go', async () => {
    const user = userEvent.setup()
    const { container } = renderWithProviders(<EpicChildren issue={epic} data={data} canEdit />)
    expect(container.querySelector('.epic-prog')?.textContent).toBe('1 of 3 done · 1 in progress')
    expect(screen.getByText('PayPal')).toBeTruthy()
    await user.click(screen.getByRole('button', { name: 'Remove from epic: WEB-2' }))
    await waitFor(() => expect(body('PATCH', '/api/issues/WEB-2')).toEqual({ epic_id: null }))
  })

  it('creates a new issue in the epic', async () => {
    const user = userEvent.setup()
    renderWithProviders(<EpicChildren issue={epic} data={data} canEdit />)
    await user.type(screen.getByRole('textbox', { name: 'New issue in epic' }), 'Refunds{Enter}')
    await waitFor(() => expect(body('POST', '/api/projects/WEB/issues')).toEqual({ title: 'Refunds', epic_id: 10 }))
  })

  it('is read-only for viewers', () => {
    renderWithProviders(<EpicChildren issue={epic} data={data} canEdit={false} />)
    expect(screen.queryByRole('button', { name: /Remove from epic/ })).toBeNull()
    expect(screen.queryByRole('textbox', { name: 'New issue in epic' })).toBeNull()
  })

  it('shows dates and the estimate sum instead of sprint and parent', async () => {
    const update = vi.fn()
    const { container } = renderWithProviders(<PropertyList issue={epic} data={data} canEdit update={update} />)
    const props = within(container.querySelector('.props') as HTMLElement)
    expect(props.queryByText('Sprint')).toBeNull()
    expect(props.queryByText('Parent')).toBeNull()
    expect(props.getByText('Target version')).toBeTruthy()
    expect(props.getByText('8 SP from 3 issues')).toBeTruthy()
    const target = props.getByRole('combobox', { name: 'Target date' }) as HTMLInputElement
    expect(target.value).toBe('31/03/2027')
    pickDate(target, '30.4.2027')
    expect(update).toHaveBeenCalledWith({ target_date: '2027-04-30' })
    await userEvent.setup().click(props.getByRole('button', { name: 'Remove date: Start' }))
    expect(update).toHaveBeenCalledWith({ start_date: null })
  })

  it('starts "from previous release": the computed day, or why there is none', async () => {
    const update = vi.fn()
    const versions = [version({ id: 1, name: '1.0', release_date: '2027-01-15' }), version({ id: 2, name: '2.0', release_date: '2027-04-30' }), version({ id: 3, name: 'Later', release_date: null })]
    const withVersions = projectData({ issue_types: [TASK, EPIC], lanes: LANES, versions })
    const { container, rerender } = renderWithProviders(<PropertyList issue={epic} data={withVersions} canEdit update={update} />)
    const props = within(container.querySelector('.props') as HTMLElement)
    await userEvent.setup().click(props.getByRole('checkbox', { name: 'from previous release' }))
    expect(update).toHaveBeenCalledWith({ start_after_release: true })
    const after = { ...epic, start_date: null, start_after_release: true, version_id: 2 }
    rerender(<PropertyList issue={after} data={withVersions} canEdit update={update} />)
    expect(props.queryByRole('combobox', { name: 'Start' })).toBeNull()
    expect(container.querySelector('.start-field')?.textContent).toContain('16/01/2027 (after 1.0)')
    // turned off: the computed day becomes the epic's own start
    await userEvent.setup().click(props.getByRole('checkbox', { name: 'from previous release' }))
    expect(update).toHaveBeenLastCalledWith({ start_after_release: false, start_date: '2027-01-16' })
    rerender(<PropertyList issue={{ ...after, version_id: 1 }} data={withVersions} canEdit update={update} />)
    expect(container.querySelector('.start-field')?.textContent).toContain('No release before the target version')
    rerender(<PropertyList issue={{ ...after, version_id: null }} data={withVersions} canEdit update={update} />)
    expect(container.querySelector('.start-field')?.textContent).toContain('No target version')
    expect(activityText(makeT('en'), { action: 'updated', field: 'start_after_release', old_value: '', new_value: 'on' })).toBe('set the start to “from previous release”')
  })

  it('shows the stored date again when saving fails', async () => {
    // like the panel's update: the error is shown as a toast, the promise resolves, the issue is unchanged
    const update = vi.fn(async () => {})
    const { container } = renderWithProviders(<PropertyList issue={epic} data={data} canEdit update={update} />)
    const start = within(container.querySelector('.props') as HTMLElement).getByRole('combobox', { name: 'Start' }) as HTMLInputElement
    pickDate(start, '2027-02-01')
    fireEvent.blur(start) // Enter, then leaving the field: one request
    await waitFor(() => expect(update).toHaveBeenCalledTimes(1))
    expect(start.value).toBe('10/01/2027')
  })

  it('refuses an impossible typed date and removes the date from the calendar', () => {
    const update = vi.fn()
    const { container } = renderWithProviders(<PropertyList issue={epic} data={data} canEdit update={update} />)
    const target = within(container.querySelector('.props') as HTMLElement).getByRole('combobox', { name: 'Target date' }) as HTMLInputElement
    pickDate(target, '31.2.2027')
    expect(update).not.toHaveBeenCalled()
    expect(target.value).toBe('31/03/2027')
    // before the start (10 Jan 2027) is not allowed either
    pickDate(target, '1.1.2027')
    expect(update).not.toHaveBeenCalled()
    fireEvent.click(target)
    fireEvent.click(screen.getByRole('button', { name: 'Remove' }))
    expect(update).toHaveBeenCalledWith({ target_date: null })
  })

  it('creates one issue when Enter is pressed twice', async () => {
    renderWithProviders(<EpicChildren issue={epic} data={data} canEdit />)
    const input = screen.getByRole('textbox', { name: 'New issue in epic' })
    fireEvent.change(input, { target: { value: 'Refunds' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    fireEvent.keyDown(input, { key: 'Enter' })
    await waitFor(() => expect((input as HTMLInputElement).value).toBe(''))
    expect(fetchMock.calls.filter((c) => c.method === 'POST')).toHaveLength(1)
  })

  it('takes a card dropped on its issues and refreshes the epic it left', async () => {
    const client = testQueryClient()
    const invalidate = vi.spyOn(client, 'invalidateQueries')
    const { container } = renderWithProviders(<><aside className="panel"><EpicChildren issue={epic} data={data} canEdit /></aside><Toaster /></>, { client })
    const zone = container.querySelector<HTMLElement>('.drop-zone')!
    // a subtask follows its parent's epic, an issue already in it has nowhere to go
    dragOver(zone, issue({ id: 21, parent_id: 5 }))
    expect(zone.className).not.toMatch(/drop-(ok|over)/)
    act(() => { endPanelDrag(false) })
    dragOver(zone, issue({ id: 2, epic_id: 10 }))
    expect(zone.className).not.toMatch(/drop-(ok|over)/)
    act(() => { endPanelDrag(false) })

    dropOnto(zone, issue({ id: 20, key: 'WEB-2', epic_id: 8, epic_key: 'WEB-8' }))
    await waitFor(() => expect(body('PATCH', '/api/issues/WEB-2')).toEqual({ epic_id: 10 }))
    expect(await screen.findByText('WEB-2 is now in WEB-10')).toBeTruthy()
    expect(invalidate).toHaveBeenCalledWith({ queryKey: qk.issue('WEB-8') })
  })

  it('asks before an epic stops being one or an issue becomes one', async () => {
    const confirm = vi.fn(() => false)
    vi.stubGlobal('confirm', confirm)
    const user = userEvent.setup()
    const update = vi.fn()
    const { unmount } = renderWithProviders(<QuickProperties issue={epic} data={data} canEdit update={update} />)
    await user.click(screen.getByRole('button', { name: 'Type' }))
    await user.click(screen.getByRole('option', { name: 'Task' }))
    expect(confirm).toHaveBeenCalledWith('No longer an epic?')
    expect(update).not.toHaveBeenCalled()
    unmount()
    const inEpic = issueDetail({ id: 5, key: 'WEB-5', type_id: 1, epic_id: 10 })
    renderWithProviders(<QuickProperties issue={inEpic} data={data} canEdit update={update} />)
    await user.click(screen.getByRole('button', { name: 'Type' }))
    await user.click(screen.getByRole('option', { name: 'Epic' }))
    expect(confirm).toHaveBeenLastCalledWith('Turn into an epic?')
    expect(update).not.toHaveBeenCalled()
  })

  it('says what an epic without issues loses when its type changes', async () => {
    const user = userEvent.setup()
    const update = vi.fn()
    const dated = issueDetail({ id: 11, key: 'WEB-11', type_id: 7, target_date: '2027-03-31' })
    renderWithProviders(<><QuickProperties issue={dated} data={data} canEdit update={update} /><DialogHost /></>)
    await user.click(screen.getByRole('button', { name: 'Type' }))
    await user.click(screen.getByRole('option', { name: 'Task' }))
    expect(screen.getByText('Its start and target dates are removed.')).toBeTruthy()
    await user.click(screen.getByRole('button', { name: 'Change type' }))
    await waitFor(() => expect(update).toHaveBeenCalledWith({ type_id: 1 }))
  })

  it('does not offer the epic type to issues with subtasks', async () => {
    const user = userEvent.setup()
    renderWithProviders(<QuickProperties issue={issueDetail({ id: 6, type_id: 1, subtask_count: 2 })} data={data} canEdit update={vi.fn()} />)
    await user.click(screen.getByRole('button', { name: 'Type' }))
    expect(screen.queryByRole('option', { name: 'Epic' })).toBeNull()
  })

  it('creates an epic with dates and without sprint; other issues with an epic', async () => {
    const user = userEvent.setup()
    const sprintData = projectData({ project: project({ use_sprints: true }), issue_types: [TASK, EPIC], lanes: LANES })
    const { unmount } = renderWithProviders(<CreateIssueModal data={sprintData} defaults={{ sprint_id: 5, type_id: 7 }} onClose={() => {}} />)
    await user.type(screen.getByRole('textbox', { name: 'Title' }), 'Search')
    pickDate(screen.getByRole('combobox', { name: 'Target date' }), '2027-03-31')
    await user.click(screen.getByRole('button', { name: /Create issue/ }))
    // an epic is estimated by its issues
    expect(screen.queryByRole('button', { name: 'Estimate' })).toBeNull()
    await waitFor(() => expect(body('POST', '/api/projects/WEB/issues')).toMatchObject({ title: 'Search', type_id: 7, sprint_id: null, estimate: null, start_date: null, target_date: '2027-03-31' }))
    expect(body('POST', '/api/projects/WEB/issues')).not.toHaveProperty('epic_id')
    unmount()
    fetchMock.calls.length = 0
    renderWithProviders(<CreateIssueModal data={sprintData} defaults={{ epic_id: 10 }} onClose={() => {}} />)
    expect(screen.getByRole('button', { name: 'Estimate' })).toBeTruthy()
    await user.type(screen.getByRole('textbox', { name: 'Title' }), 'Refunds')
    await user.click(screen.getByRole('button', { name: /Create issue/ }))
    await waitFor(() => expect(body('POST', '/api/projects/WEB/issues')).toMatchObject({ title: 'Refunds', epic_id: 10 }))
  })

  it('offers an epic picker on other issues', () => {
    const client = testQueryClient()
    client.setQueryData(qk.issues('WEB'), [epic, issue({ id: 5, key: 'WEB-5', epic_id: 10 })])
    renderWithProviders(<PropertyList issue={issueDetail({ id: 5, key: 'WEB-5', epic_id: 10 })} data={data} canEdit update={vi.fn()} />, { client })
    expect(screen.getByRole('button', { name: 'Epic' }).textContent).toContain('Checkout')
    expect(screen.getByText('Sprint')).toBeTruthy()
  })

  it('shows a subtask’s epic with the parent it comes from (visible, not only on hover)', () => {
    const client = testQueryClient()
    client.setQueryData(qk.issues('WEB'), [epic, issue({ id: 5, key: 'WEB-5', epic_id: 10 }), issue({ id: 6, key: 'WEB-6', parent_id: 5, parent_key: 'WEB-5' })])
    const { container } = renderWithProviders(<PropertyList issue={issueDetail({ id: 6, key: 'WEB-6', parent_id: 5, parent_key: 'WEB-5' })} data={data} canEdit update={vi.fn()} />, { client })
    expect(screen.queryByRole('button', { name: 'Epic' })).toBeNull()
    expect(container.querySelector('.epic-via')?.textContent).toBe('Checkoutvia WEB-5')
  })

  it('a subtask that loses its parent keeps the parent’s epic', async () => {
    const client = testQueryClient()
    client.setQueryData(qk.issues('WEB'), [epic, issue({ id: 5, key: 'WEB-5', epic_id: 10 }), issue({ id: 6, key: 'WEB-6', parent_id: 5, parent_key: 'WEB-5' })])
    const update = vi.fn()
    const user = userEvent.setup()
    renderWithProviders(<PropertyList issue={issueDetail({ id: 6, key: 'WEB-6', parent_id: 5, parent_key: 'WEB-5' })} data={data} canEdit update={update} />, { client })
    await user.click(screen.getByRole('button', { name: 'Parent' }))
    await user.click(screen.getByRole('option', { name: 'None' }))
    expect(update).toHaveBeenCalledWith({ parent_id: null, epic_id: 10 })
  })

  it('shows the epic of issues in a closed sprint', async () => {
    const closed = projectData({ issue_types: [TASK, EPIC], lanes: LANES, sprints: [sprint({ id: 4, state: 'closed' })] })
    const client = testQueryClient()
    // the default list leaves closed sprints out
    client.setQueryData(qk.issues('WEB'), [epic])
    const parent = issue({ id: 5, key: 'WEB-5', epic_id: 10, epic_key: 'WEB-10', sprint_id: 4 })
    const sub = issue({ id: 6, key: 'WEB-6', parent_id: 5, parent_key: 'WEB-5', sprint_id: 4 })
    client.setQueryData(qk.issuesWithClosed('WEB'), [epic, parent, sub])
    const { unmount } = renderWithProviders(<PropertyList issue={issueDetail(parent)} data={closed} canEdit update={vi.fn()} />, { client })
    expect(screen.getByRole('button', { name: 'Epic' }).textContent).toContain('Checkout')
    unmount()
    const { container } = renderWithProviders(<PropertyList issue={issueDetail(sub)} data={closed} canEdit update={vi.fn()} />, { client })
    expect(container.querySelector('.epic-via')?.textContent).toBe('Checkoutvia WEB-5')
  })

  it('formats date changes in the history', () => {
    const t = makeT('en')
    expect(activityText(t, { action: 'updated', field: 'target_date', old_value: '', new_value: '2027-03-31' }, 'de')).toBe('set the target date to “31.03.2027”')
  })
})

describe('epic cache refresh', () => {
  const stale = (client: ReturnType<typeof testQueryClient>, key: string) => client.getQueryState(qk.issue(key))?.isInvalidated
  const seeded = (...keys: string[]) => {
    const client = testQueryClient()
    for (const k of keys) client.setQueryData(qk.issue(k), issueDetail({ key: k }))
    return client
  }
  let update: (b: IssuePatch) => Promise<boolean>
  function Actions({ issue: i }: { issue: IssueDetail }) {
    update = useIssueActions(i, () => {}).update
    return null
  }

  it('refreshes the epic an issue leaves and the one it joins', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'PATCH /api/issues/WEB-5': issueDetail({ key: 'WEB-5', epic_id: 11, epic_key: 'WEB-11' }) }).fn)
    const client = seeded('WEB-10', 'WEB-11', 'WEB-12')
    renderWithProviders(<Actions issue={issueDetail({ key: 'WEB-5', epic_id: 10, epic_key: 'WEB-10' })} />, { client })
    await act(() => update({ epic_id: 11 }))
    expect(stale(client, 'WEB-10')).toBe(true)
    expect(stale(client, 'WEB-11')).toBe(true)
    expect(stale(client, 'WEB-12')).toBe(false)
  })

  it('“Turn into a separate issue” keeps the parent’s epic', async () => {
    fetchMock = mockFetch({ 'PATCH /api/issues/WEB-6': issueDetail({ key: 'WEB-6', epic_id: 10, epic_key: 'WEB-10' }), 'POST /api/issues/WEB-6/links': {} })
    vi.stubGlobal('fetch', fetchMock.fn)
    const client = seeded('WEB-10')
    client.setQueryData(qk.issues('WEB'), [issue({ id: 5, key: 'WEB-5', epic_id: 10 })])
    let detach: () => Promise<void> = async () => {}
    function Detach() {
      detach = useIssueActions(issueDetail({ id: 6, key: 'WEB-6', parent_id: 5, parent_key: 'WEB-5' }), () => {}).detach
      return null
    }
    renderWithProviders(<Detach />, { client })
    await act(() => detach())
    expect(body('PATCH', '/api/issues/WEB-6')).toEqual({ parent_id: null, epic_id: 10 })
    expect(stale(client, 'WEB-10')).toBe(true)
  })

  it('refreshes the issues of an epic that changes its type', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'PATCH /api/issues/WEB-10': issueDetail({ key: 'WEB-10', type_id: 1 }) }).fn)
    const client = seeded('WEB-2', 'OPS-2')
    const epic = issueDetail({ key: 'WEB-10', type_id: 7, child_count: 1, children: [issue({ key: 'WEB-2', epic_id: 10 })] })
    renderWithProviders(<Actions issue={epic} />, { client })
    await act(() => update({ type_id: 1 }))
    expect(stale(client, 'WEB-2')).toBe(true)
    expect(stale(client, 'OPS-2')).toBe(false)
  })

  it('refreshes the epic an issue is taken from in “Add issue”', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'PATCH /api/issues/WEB-5': issueDetail({ key: 'WEB-5', epic_id: 10 }) }).fn)
    const client = seeded('WEB-11')
    client.setQueryData(qk.issues('WEB'), [issue({ id: 11, key: 'WEB-11', type_id: 7, title: 'Search' }), issue({ id: 5, key: 'WEB-5', title: 'Filters', epic_id: 11, epic_key: 'WEB-11' })])
    const data = projectData({ issue_types: [TASK, EPIC], lanes: LANES })
    const user = userEvent.setup()
    renderWithProviders(<EpicChildren issue={issueDetail({ id: 10, key: 'WEB-10', type_id: 7, children: [] })} data={data} canEdit />, { client })
    await user.click(screen.getByRole('button', { name: 'Add issue' }))
    await user.click(screen.getByRole('option', { name: /Filters/ }))
    await waitFor(() => expect(stale(client, 'WEB-11')).toBe(true))
  })

  it('refreshes open issues when the epic type changes', async () => {
    const client = seeded('WEB-3')
    client.setQueryData(qk.issuesWithClosed('WEB'), [])
    const user = userEvent.setup()
    renderWithProviders(<TypesTab data={projectData({ project: project({ role: 'owner' }), issue_types: [TASK, EPIC] })} />, { client })
    await user.click(screen.getByRole('radio', { name: 'No epic type' }))
    await waitFor(() => expect(stale(client, 'WEB-3')).toBe(true))
  })
})

describe('epic type setting', () => {
  const render = (types: IssueType[]) => {
    const client = testQueryClient()
    client.setQueryData(qk.issuesWithClosed('WEB'), [issue({ id: 1, type_id: 7 })])
    const data = projectData({ project: project({ role: 'owner' }), issue_types: types })
    return renderWithProviders(<TypesTab data={data} />, { client })
  }

  it('makes a type the epic type, never the default one', async () => {
    const user = userEvent.setup()
    render([TASK, { ...EPIC, is_epic: false }])
    const radios = screen.getAllByRole('radio', { name: 'Epic' })
    expect(radios[0]).toHaveProperty('disabled', true) // Task is the default
    await user.click(radios[1])
    await waitFor(() => expect(body('PATCH', '/api/issue-types/7')).toEqual({ is_epic: true, adopt_links: false }))
  })

  it('warns that deleting the epic type ends the epics', async () => {
    const confirm = vi.fn(() => false)
    vi.stubGlobal('confirm', confirm)
    const user = userEvent.setup()
    render([TASK, EPIC])
    await user.click(screen.getAllByRole('button', { name: 'Delete' })[1])
    expect(confirm).toHaveBeenCalled()
    expect(fetchMock.calls.some((c) => c.method === 'DELETE')).toBe(false)
  })

  it('can leave the project without an epic type', async () => {
    const user = userEvent.setup()
    render([TASK, EPIC])
    await user.click(screen.getByRole('radio', { name: 'No epic type' }))
    await waitFor(() => expect(body('PATCH', '/api/issue-types/7')).toEqual({ is_epic: false }))
  })
})
