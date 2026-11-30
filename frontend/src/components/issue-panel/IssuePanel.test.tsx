// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { qk } from '../../api'
import { issueDetail, projectData } from '../../test/fixtures'
import { mockFetch, renderWithProviders, testQueryClient } from '../../test/render'
import IssuePanel from './IssuePanel'

beforeEach(() => vi.stubGlobal('fetch', mockFetch({}).fn)) // links/refs: 404 is fine here
afterEach(() => vi.unstubAllGlobals())

describe('IssuePanel layout', () => {
  it('keeps the properties before the description, inside the side-rail wrappers', async () => {
    const client = testQueryClient()
    const issue = issueDetail({ key: 'WEB-1', title: 'Hero section', description: 'Some **text**' })
    client.setQueryData(qk.issue('WEB-1'), issue)
    client.setQueryData(qk.project('WEB'), projectData())
    const { container } = renderWithProviders(<IssuePanel issueKey="WEB-1" onClose={() => {}} />, { client })
    expect(await screen.findByText('Hero section')).toBeTruthy()

    const body = container.querySelector('.panel-scroll > .panel-body')
    const side = body?.querySelector(':scope > .panel-side')
    const main = body?.querySelector(':scope > .panel-main')
    expect(side?.querySelector('.props')).toBeTruthy()
    expect(main?.textContent).toContain('text')
    // narrow panels (and phones) show the same order as before: properties, then description
    expect(side!.compareDocumentPosition(main!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })
})

describe('IssuePanel more menu', () => {
  const open = (over: Parameters<typeof issueDetail>[0]) => {
    const client = testQueryClient()
    const issue = issueDetail({ key: 'WEB-1', title: 'Hero section', ...over })
    client.setQueryData(qk.issue('WEB-1'), issue)
    client.setQueryData(qk.project('WEB'), projectData())
    return renderWithProviders(<IssuePanel issueKey="WEB-1" onClose={() => {}} />, { client })
  }

  it('duplicates the issue (with subtasks when it has any)', async () => {
    const f = mockFetch({ 'POST /api/issues/WEB-1/clone': issueDetail({ key: 'WEB-9' }) })
    vi.stubGlobal('fetch', f.fn)
    const user = userEvent.setup()
    open({ subtask_count: 2 })
    await user.click(await screen.findByRole('button', { name: 'More actions' }))
    expect(screen.queryByRole('option', { name: 'Turn into a separate issue' })).toBeNull()
    await user.click(screen.getByRole('option', { name: 'Duplicate with subtasks' }))
    const call = f.calls.find((c) => c.url === '/api/issues/WEB-1/clone')
    expect(call?.method).toBe('POST')
    expect(JSON.parse(String(call?.init?.body))).toEqual({ subtasks: true })
  })

  it('turns a subtask into a separate issue', async () => {
    const f = mockFetch({ 'PATCH /api/issues/WEB-1': issueDetail({ key: 'WEB-1' }), 'POST /api/issues/WEB-1/links': {} })
    vi.stubGlobal('fetch', f.fn)
    const confirm = vi.fn(() => true) // confirmDialog without a DialogHost
    vi.stubGlobal('confirm', confirm)
    const user = userEvent.setup()
    open({ parent_id: 7, parent_key: 'WEB-7' })
    await user.click(await screen.findByRole('button', { name: 'More actions' }))
    expect(screen.queryByRole('option', { name: 'Duplicate with subtasks' })).toBeNull()
    await user.click(screen.getByRole('option', { name: 'Turn into a separate issue' }))
    // asks first, then detaches and links the former parent
    expect(confirm).toHaveBeenCalledWith('Detach as a separate issue?')
    await waitFor(() => expect(f.calls.some((c) => c.url === '/api/issues/WEB-1/links')).toBe(true))
    const call = f.calls.find((c) => c.method === 'PATCH')
    expect(JSON.parse(String(call?.init?.body))).toEqual({ parent_id: null })
    const link = f.calls.find((c) => c.url === '/api/issues/WEB-1/links')
    expect(JSON.parse(String(link?.init?.body))).toEqual({ target_key: 'WEB-7', type: 'relates' })
  })

  it('is hidden for viewers', async () => {
    open({ role: 'viewer' })
    await screen.findByText('Hero section')
    expect(screen.queryByRole('button', { name: 'More actions' })).toBeNull()
  })
})
