// @vitest-environment jsdom
import { act, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { qk } from '../../api'
import { issue, issueDetail, projectData } from '../../test/fixtures'
import { endPanelDrag, startPanelDrag } from '../../features/panel-drop/panelDrop'
import { mockFetch, renderWithProviders, testQueryClient } from '../../test/render'
import { useLocation } from 'react-router'
import IssuePanel from './IssuePanel'
import { useFullPanel } from './fullPanel'
import { copyText } from '../../lib/clipboard'

vi.mock('../../lib/clipboard', () => ({ copyText: vi.fn(async () => true) }))

beforeEach(() => vi.stubGlobal('fetch', mockFetch({}).fn)) // links/refs: 404 is fine here
afterEach(() => vi.unstubAllGlobals())

/** The panel on a desktop, not full screen (phones can't switch it). */
const DESKTOP = { full: false, mobile: false, toggle: () => {} }

describe('IssuePanel layout', () => {
  it('keeps the properties before the description, inside the side-rail wrappers', async () => {
    const client = testQueryClient()
    const issue = issueDetail({ key: 'WEB-1', title: 'Hero section', description: 'Some **text**' })
    client.setQueryData(qk.issue('WEB-1'), issue)
    client.setQueryData(qk.project('WEB'), projectData())
    const { container } = renderWithProviders(<IssuePanel issueKey="WEB-1" onClose={() => {}} full={DESKTOP} />, { client })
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
  const open = (over: Parameters<typeof issueDetail>[0], full = DESKTOP) => {
    const client = testQueryClient()
    const issue = issueDetail({ key: 'WEB-1', title: 'Hero section', ...over })
    client.setQueryData(qk.issue('WEB-1'), issue)
    client.setQueryData(qk.project('WEB'), projectData())
    return renderWithProviders(<IssuePanel issueKey="WEB-1" onClose={() => {}} full={full} />, { client })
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

  it('offers viewers only a new tab', async () => {
    const win = vi.fn()
    vi.stubGlobal('open', win)
    const user = userEvent.setup()
    open({ role: 'viewer' })
    await user.click(await screen.findByRole('button', { name: 'More actions' }))
    expect(screen.getAllByRole('option').map((o) => o.textContent)).toEqual(['Open in new tab'])
    await user.click(screen.getByRole('option', { name: 'Open in new tab' }))
    expect(win).toHaveBeenCalledWith('/i/WEB-1?full=1', '_blank', 'noopener')
  })

  it('copies a link that opens the issue full screen', async () => {
    const user = userEvent.setup()
    open({ role: 'viewer' })
    await user.click(await screen.findByRole('button', { name: 'Copy link' }))
    expect(copyText).toHaveBeenCalledWith(`${window.location.origin}/i/WEB-1?full=1`)
  })

  it('has no menu for viewers on phones (no new tab there)', async () => {
    open({ role: 'viewer' }, { full: false, mobile: true, toggle: () => {} })
    await screen.findByText('Hero section')
    expect(screen.queryByRole('button', { name: 'More actions' })).toBeNull()
  })
})

describe('IssuePanel full screen', () => {
  // The panel as Layout mounts it: full screen state from useFullPanel (device setting, ?full=1).
  function Panel() {
    const full = useFullPanel()
    const loc = useLocation()
    return <><IssuePanel issueKey="WEB-1" onClose={() => {}} full={full} /><output>{loc.search}</output></>
  }
  const open = (route = '/p/WEB/board?issue=WEB-1') => {
    const client = testQueryClient()
    client.setQueryData(qk.issue('WEB-1'), issueDetail({ key: 'WEB-1', title: 'Hero section' }))
    client.setQueryData(qk.project('WEB'), projectData())
    return renderWithProviders(<Panel />, { client, route })
  }
  beforeEach(() => { localStorage.clear(); sessionStorage.clear() })

  it('switches with the button and F, remembered on this device', async () => {
    const user = userEvent.setup()
    const { container, unmount } = open()
    const button = await screen.findByRole('button', { name: 'Full screen' })
    expect(button.getAttribute('aria-pressed')).toBe('false')
    await user.click(button)
    expect(container.querySelector('.panel.full')).toBeTruthy()
    expect(button.getAttribute('aria-pressed')).toBe('true')
    expect(button.title).toBe('Exit full screen (F)')
    expect(localStorage.getItem('kanban:panel-full')).toBe('1')
    unmount()

    const again = open()
    await screen.findByText('Hero section')
    expect(again.container.querySelector('.panel.full')).toBeTruthy()
    await user.keyboard('f')
    expect(again.container.querySelector('.panel.full')).toBeNull()
    expect(localStorage.getItem('kanban:panel-full')).toBe('0')
  })

  it('shows a new tab (?full=1) full screen and drops the parameter when switched off', async () => {
    const user = userEvent.setup()
    const { container } = open('/p/WEB/board?issue=WEB-1&full=1')
    await user.click(await screen.findByRole('button', { name: 'Full screen' }))
    expect(container.querySelector('.panel.full')).toBeNull()
    expect(screen.getByRole('status').textContent).toBe('?issue=WEB-1')
  })

  it('no longer forces full screen once switched in this tab (older history entries keep ?full=1)', async () => {
    const user = userEvent.setup()
    const first = open('/p/WEB/board?issue=WEB-1&full=1')
    await user.click(await screen.findByRole('button', { name: 'Full screen' }))
    first.unmount()
    const back = open('/p/WEB/board?issue=WEB-1&full=1')
    await screen.findByText('Hero section')
    expect(back.container.querySelector('.panel.full')).toBeNull()
  })

  it('leaves F alone while typing, with ⌘/Ctrl (find), with a menu open and during a drag', async () => {
    const user = userEvent.setup()
    const { container } = open()
    await screen.findByText('Hero section')
    const isFull = () => !!container.querySelector('.panel.full')
    await user.click(screen.getAllByRole('textbox')[0]!)
    await user.keyboard('f')
    expect(isFull()).toBe(false)
    ;(document.activeElement as HTMLElement).blur()
    await user.keyboard('{Meta>}f{/Meta}{Control>}f{/Control}')
    expect(isFull()).toBe(false)
    const menu = document.body.appendChild(Object.assign(document.createElement('div'), { className: 'menu' }))
    await user.keyboard('f')
    expect(isFull()).toBe(false)
    menu.remove()
    act(() => startPanelDrag(issue({ id: 4 }), 'FLUID'))
    await user.keyboard('f')
    expect(isFull()).toBe(false)
    act(() => { endPanelDrag(false) })
    await user.keyboard('f')
    expect(isFull()).toBe(true)
  })

  it('has nothing to switch on phones', async () => {
    vi.stubGlobal('matchMedia', (q: string) => ({ matches: true, media: q, addEventListener: () => {}, removeEventListener: () => {} }))
    localStorage.setItem('kanban:panel-full', '1')
    const { container } = open('/p/WEB/board?issue=WEB-1&full=1')
    await screen.findByText('Hero section')
    expect(screen.queryByRole('button', { name: /full screen/i })).toBeNull()
    expect(container.querySelector('.panel.full')).toBeNull()
  })
})
