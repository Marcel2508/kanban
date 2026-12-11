// @vitest-environment jsdom
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Route, Routes, useLocation } from 'react-router'
import type { Issue, ProjectData } from '../../api'
import { APP_EVENTS } from '../../hooks/useWindowEvent'
import { mockFetch, renderWithProviders } from '../../test/render'
import RoadmapRoute from './RoadmapPage'
import { EPICS, roadmapProject } from './testData'

function Probe() {
  const loc = useLocation()
  return <div data-testid="search">{loc.search}</div>
}

function setup({ data = roadmapProject(), issues = EPICS, routes = {} }: { data?: ProjectData; issues?: Issue[]; routes?: Parameters<typeof mockFetch>[0] } = {}) {
  const f = mockFetch({
    'GET /api/projects/WEB': data,
    'GET /api/projects/WEB/issues': issues,
    'PATCH /api/issues/WEB-18': (init: RequestInit | undefined) => ({ ...EPICS[0], ...JSON.parse(String(init?.body)) }),
    'PATCH /api/issues/WEB-22': (init: RequestInit | undefined) => ({ ...EPICS[1], ...JSON.parse(String(init?.body)) }),
    'PATCH /api/issues/WEB-25': (init: RequestInit | undefined) => ({ ...EPICS[3], ...JSON.parse(String(init?.body)) }),
    'PATCH /api/versions/2': { id: 2 },
    'POST /api/projects/WEB/versions': { id: 9, name: '1.2' },
    ...routes,
  })
  vi.stubGlobal('fetch', f.fn)
  const r = renderWithProviders(
    <Routes><Route path="/p/:key/roadmap" element={<><RoadmapRoute /><Probe /></>} /></Routes>,
    { route: '/p/WEB/roadmap' },
  )
  return { ...r, calls: f.calls }
}

/** The roadmap loaded, with "Edit" switched on (dates can be changed only then). */
async function editMode() {
  await screen.findByRole('heading', { name: 'Roadmap' })
  fireEvent.click(screen.getByRole('button', { name: 'Edit' }))
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date(2026, 10, 30, 12))
  vi.stubGlobal('EventSource', class { onmessage = null; close() {} })
  localStorage.clear()
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

const bar = (name: RegExp) => screen.getAllByRole('button', { name }).find((b) => b.classList.contains('rm-bar') || b.classList.contains('rm-dia'))!

describe('roadmap page', () => {
  it('draws bars, milestones, release flags and the tray', async () => {
    const { container } = setup()
    await editMode()
    const checkout = bar(/^Checkout & payments, 9 Nov 2026 – 25 Jan 2027/)
    expect(checkout.className).toContain('rm-bar')
    expect(bar(/^Blog migration, 15 Mar 2027/).className).toContain('rm-dia')
    // left column with keys, status and progress
    expect(screen.getByText('WEB-18')).toBeTruthy()
    expect(screen.getByText('4 of 7')).toBeTruthy()
    // the plain task is no epic
    expect(screen.queryByText('A plain task')).toBeNull()
    // tray: epics without target
    const tray = container.querySelector('.rm-tray')!
    expect(tray.textContent).toContain('Epics without a date · 1')
    expect(tray.textContent).toContain('Newsletter & CRM')
    // release flags: only versions with a date; released ones green
    const flags = [...container.querySelectorAll('.rm-flag')]
    expect(flags.map((f) => f.textContent)).toEqual(['◆ 0.9 2 Nov', '◆ 1.1 31 Jan'])
    expect(flags[0]!.className).toContain('released')
    expect(container.querySelectorAll('.rm-relline')).toHaveLength(2)
    expect(container.querySelector('.rm-today')?.textContent).toBe('Today')
    // editors get drag handles and the release hint
    expect(container.querySelectorAll('.rm-handle').length).toBeGreaterThan(0)
    expect(screen.getByText('Click: add release')).toBeTruthy()
  })

  it('shows open epics by default; the status filter adds the done ones', async () => {
    setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
    expect(screen.queryAllByRole('button', { name: /^Hero & home page redesign/ })).toHaveLength(0)
    expect(bar(/^Checkout & payments/)).toBeTruthy()
    const pill = screen.getByRole('button', { name: 'Status' })
    expect(pill.textContent).toContain('Open only')
    expect(pill.className).not.toContain('active')
    fireEvent.click(pill)
    fireEvent.click(screen.getByRole('option', { name: 'Open + done' }))
    expect(bar(/^Hero & home page redesign/).className).toContain('done')
    expect(screen.getByRole('button', { name: 'Status' }).className).toContain('active')
  })

  it('opens the epic in the panel on click', async () => {
    setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
    fireEvent.click(bar(/^Checkout & payments/))
    expect(screen.getByTestId('search').textContent).toBe('?issue=WEB-18')
    fireEvent.click(screen.getByRole('button', { name: /Newsletter & CRM/ }))
    expect(screen.getByTestId('search').textContent).toBe('?issue=WEB-25')
  })

  it('dragging the right edge changes the target date (snapped to days)', async () => {
    const { container, calls } = setup()
    await editMode()
    const end = container.querySelector('.rm-bar[data-epic="WEB-18"] .rm-handle.end')!
    // months zoom: 4.8 px per day (jsdom has no layout, so the scale width is used)
    fireEvent.pointerDown(end, { clientX: 500, button: 0 })
    fireEvent.pointerMove(window, { clientX: 534 })
    expect(container.querySelector('.rm-draglabel')?.textContent).toBe('9 Nov 2026 – 1 Feb 2027')
    fireEvent.pointerUp(window, { clientX: 534 })
    // the click that follows the drag does not open the panel
    fireEvent.click(bar(/^Checkout & payments/))
    expect(screen.getByTestId('search').textContent).toBe('')
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
    const patch = calls.find((c) => c.method === 'PATCH')!
    expect(patch.url).toBe('/api/issues/WEB-18')
    expect(JSON.parse(String(patch.init?.body))).toEqual({ target_date: '2027-02-01' })
  })

  it('grabbing an empty spot pans the timeline sideways; a bar still moves the epic', async () => {
    const { container, calls } = setup()
    await editMode()
    const scroll = container.querySelector<HTMLElement>('.rm-scroll')!
    scroll.scrollLeft = 200
    const row = container.querySelector('.rm-row')!
    fireEvent.pointerDown(row, { clientX: 400, button: 0, pointerType: 'mouse' })
    fireEvent.pointerMove(window, { clientX: 402 }) // jitter is no pan
    expect(scroll.scrollLeft).toBe(200)
    fireEvent.pointerMove(window, { clientX: 280 })
    expect(scroll.scrollLeft).toBe(320)
    expect(container.querySelector('.rm')!.className).toContain('is-dragging')
    fireEvent.pointerUp(window)
    expect(container.querySelector('.rm')!.className).not.toContain('is-dragging')
    // the click after a pan opens nothing (here: no new-release popover)
    fireEvent.click(container.querySelector('.rm-rel')!)
    expect(container.ownerDocument.querySelector('.rm-pop')).toBeNull()
    // touch scrolls natively, no pan by script
    fireEvent.pointerDown(row, { clientX: 400, button: 0, pointerType: 'touch' })
    fireEvent.pointerMove(window, { clientX: 200 })
    fireEvent.pointerUp(window)
    expect(scroll.scrollLeft).toBe(320)
    // grabbing a bar moves the epic, not the view
    const b = container.querySelector('.rm-bar[data-epic="WEB-18"]')!
    fireEvent.pointerDown(b, { clientX: 300, button: 0, pointerType: 'mouse' })
    fireEvent.pointerMove(window, { clientX: 300 - 4.8 * 9 })
    fireEvent.pointerUp(window)
    expect(scroll.scrollLeft).toBe(320)
    await waitFor(() => expect(calls.filter((c) => c.method === 'PATCH')).toHaveLength(1))
  })

  it('dragging a bar moves start and target together', async () => {
    const { container, calls } = setup()
    await editMode()
    const b = container.querySelector('.rm-bar[data-epic="WEB-18"]')!
    fireEvent.pointerDown(b, { clientX: 300, button: 0 })
    fireEvent.pointerMove(window, { clientX: 300 - 4.8 * 9 })
    fireEvent.pointerUp(window)
    await waitFor(() => expect(calls.filter((c) => c.method === 'PATCH')).toHaveLength(1))
    expect(JSON.parse(String(calls.find((c) => c.method === 'PATCH')!.init?.body))).toEqual({ start_date: '2026-10-31', target_date: '2027-01-16' })
  })

  it('the start edge stops at the target; a milestone moves its target', async () => {
    const { container, calls } = setup()
    await editMode()
    const start = container.querySelector('.rm-bar[data-epic="WEB-18"] .rm-handle.start')!
    fireEvent.pointerDown(start, { clientX: 100, button: 0 })
    fireEvent.pointerMove(window, { clientX: 100 + 4.8 * 400 })
    fireEvent.pointerUp(window)
    const dia = container.querySelector('.rm-dia[data-epic="WEB-22"]')!
    fireEvent.pointerDown(dia, { clientX: 100, button: 0 })
    fireEvent.pointerMove(window, { clientX: 100 - 4.8 * 14 })
    fireEvent.pointerUp(window)
    await waitFor(() => expect(calls.filter((c) => c.method === 'PATCH')).toHaveLength(2))
    const patches = calls.filter((c) => c.method === 'PATCH').map((c) => [c.url, JSON.parse(String(c.init?.body))])
    expect(patches).toEqual([['/api/issues/WEB-18', { start_date: '2027-01-25' }], ['/api/issues/WEB-22', { target_date: '2027-03-01' }]])
  })

  it('a milestone with a hidden start after its new target loses the start', async () => {
    // e.g. the target came from a release that was moved before the start
    const issues = EPICS.map((e) => (e.key === 'WEB-22' ? { ...e, start_date: '2027-04-01' } : e))
    const { container, calls } = setup({ issues })
    await editMode()
    const dia = container.querySelector('.rm-dia[data-epic="WEB-22"]')!
    fireEvent.pointerDown(dia, { clientX: 100, button: 0 })
    fireEvent.pointerMove(window, { clientX: 100 - 4.8 * 14 })
    fireEvent.pointerUp(window)
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
    const patch = calls.find((c) => c.method === 'PATCH')!
    expect([patch.url, JSON.parse(String(patch.init?.body))]).toEqual(['/api/issues/WEB-22', { target_date: '2027-03-01', start_date: null }])
  })

  it('editing is off by default: nothing moves until "Edit" (or E) is on', async () => {
    const { container, calls } = setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
    const edit = screen.getByRole('button', { name: 'Edit' })
    expect(edit.getAttribute('aria-pressed')).toBe('false')
    // locked: no handles, a drag and a click into the release row do nothing
    expect(container.querySelector('.rm-handle')).toBeNull()
    const b = container.querySelector('.rm-bar[data-epic="WEB-18"]')!
    fireEvent.pointerDown(b, { clientX: 300, button: 0 })
    fireEvent.pointerMove(window, { clientX: 300 - 4.8 * 9 })
    fireEvent.pointerUp(window)
    fireEvent.click(container.querySelector('.rm-rel')!, { clientX: 0 })
    expect(screen.queryByRole('form', { name: 'New release' })).toBeNull()
    // E switches it on and off (not while typing)
    fireEvent.keyDown(window, { key: 'e' })
    expect(edit.getAttribute('aria-pressed')).toBe('true')
    expect(container.querySelector('.rm-handle')).toBeTruthy()
    fireEvent.keyDown(window, { key: 'e' })
    expect(edit.getAttribute('aria-pressed')).toBe('false')
    const input = document.createElement('input')
    document.body.appendChild(input)
    fireEvent.keyDown(input, { key: 'e' })
    expect(edit.getAttribute('aria-pressed')).toBe('false')
    input.remove()
    expect(calls.filter((c) => c.method !== 'GET')).toHaveLength(0)
  })

  it('viewers read only: no handles, no dragging, no release creation', async () => {
    const { container, calls } = setup({ data: roadmapProject('viewer') })
    await screen.findByRole('heading', { name: 'Roadmap' })
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
    await screen.findByRole('heading', { name: 'Roadmap' })
    expect(screen.getByText('Read-only access')).toBeTruthy()
    expect(container.querySelectorAll('.rm-handle')).toHaveLength(0)
    expect(container.querySelectorAll('.draggable')).toHaveLength(0)
    expect(screen.queryByText('Click: add release')).toBeNull()
    expect(screen.queryByRole('button', { name: /New epic/ })).toBeNull()
    const b = container.querySelector('.rm-bar[data-epic="WEB-18"]')!
    fireEvent.pointerDown(b, { clientX: 300, button: 0 })
    fireEvent.pointerMove(window, { clientX: 400 })
    fireEvent.pointerUp(window)
    fireEvent.click(b)
    expect(screen.getByTestId('search').textContent).toBe('?issue=WEB-18')
    expect(calls.some((c) => c.method === 'PATCH')).toBe(false)
  })

  it('shows the hover tooltip with period, version, progress and status', async () => {
    setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
    fireEvent.pointerEnter(bar(/^Checkout & payments/), { pointerType: 'mouse' })
    const tip = screen.getByRole('tooltip')
    expect(tip.className).not.toContain('above')
    expect(tip.textContent).toContain('9 Nov 2026 – 25 Jan 2027')
    expect(tip.textContent).toContain('1.1 (31 Jan 2027)')
    expect(tip.textContent).toContain('4 of 7 issues done')
    expect(tip.textContent).toContain('Doing')
  })

  it('an epic with only a start (a customer ticket) runs up to today with an open end', async () => {
    const ticket = { ...EPICS[3]!, id: 26, key: 'WEB-26', title: 'Login fails', start_date: '2026-11-23' }
    const { container } = setup({ issues: [...EPICS, ticket] })
    await editMode()
    const b = bar(/^Login fails, since 23 Nov 2026/)
    expect(b.className).toContain('open-end')
    // moved by its edges only; the end gives it a target
    expect(b.className).not.toContain('draggable')
    expect(b.querySelector('.rm-handle.end')?.getAttribute('title')).toBe('Drag to set a target date')
    expect(b.parentElement?.querySelector('.rm-end')?.textContent).toContain('open')
    expect(container.querySelector('.rm-tray')?.textContent).not.toContain('Login fails')
  })

  it('progress can be hidden (views for customers): no fill, counts or tooltip line', async () => {
    const { container } = setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
    expect(container.querySelectorAll('.rm-bar .fill').length).toBeGreaterThan(0)
    fireEvent.click(screen.getByRole('button', { name: 'Progress' }))
    fireEvent.click(screen.getByRole('option', { name: 'Hide' }))
    expect(screen.getByRole('button', { name: 'Progress' }).textContent).toContain('hidden')
    expect(container.querySelectorAll('.rm-bar .fill')).toHaveLength(0)
    expect(screen.queryByText('4 of 7')).toBeNull()
    expect(bar(/^Blog migration/).parentElement?.textContent).not.toMatch(/\d\/\d/)
    fireEvent.pointerEnter(bar(/^Checkout & payments/), { pointerType: 'mouse' })
    expect(screen.getByRole('tooltip').textContent).not.toContain('issues done')
    expect(screen.getByTestId('search').textContent).toContain('progress=0')
  })

  it('a click into the release row creates a version', async () => {
    const { container, calls } = setup()
    await editMode()
    fireEvent.click(container.querySelector('.rm-rel')!, { clientX: 0 })
    const form = screen.getByRole('form', { name: 'New release' })
    // jsdom has no layout: the click lands on the first day of the range
    expect((within(form).getByRole('combobox', { name: 'Release date' }) as HTMLInputElement).value).toBe('01/10/2026')
    // picking another day in the calendar keeps the popover open
    fireEvent.click(within(form).getByRole('combobox', { name: 'Release date' }))
    fireEvent.pointerDown(screen.getByRole('gridcell', { name: 'Friday, 2 October 2026' }))
    fireEvent.click(screen.getByRole('gridcell', { name: 'Friday, 2 October 2026' }))
    expect(screen.getByRole('form', { name: 'New release' })).toBeTruthy()
    fireEvent.change(screen.getByPlaceholderText('1.2'), { target: { value: '1.2' } })
    fireEvent.submit(form)
    await waitFor(() => expect(calls.some((c) => c.method === 'POST')).toBe(true))
    expect(JSON.parse(String(calls.find((c) => c.method === 'POST')!.init?.body))).toEqual({ name: '1.2', release_date: '2026-10-02' })
  })

  it('dragging a release flag changes its release date', async () => {
    const { container, calls } = setup()
    await editMode()
    const flag = [...container.querySelectorAll('.rm-flag')].find((f) => f.textContent?.includes('1.1'))!
    fireEvent.pointerDown(flag, { clientX: 200, button: 0 })
    fireEvent.pointerMove(window, { clientX: 200 + 4.8 * 3 })
    fireEvent.pointerUp(window)
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
    const patch = calls.find((c) => c.method === 'PATCH')!
    expect(patch.url).toBe('/api/versions/2')
    expect(JSON.parse(String(patch.init?.body))).toEqual({ release_date: '2027-02-03' })
  })

  it('dropping a tray chip on the timeline sets the target date', async () => {
    const { calls } = setup()
    await editMode()
    const chip = screen.getByRole('button', { name: /Newsletter & CRM/ })
    fireEvent.pointerDown(chip, { clientX: 50, clientY: 50, button: 0 })
    // without layout every rect is 0×0 at the origin: (0, 0) is "over the timeline", at its first day
    fireEvent.pointerMove(window, { clientX: 0, clientY: 0 })
    fireEvent.pointerUp(window)
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
    const patch = calls.find((c) => c.method === 'PATCH')!
    expect(patch.url).toBe('/api/issues/WEB-25')
    expect(JSON.parse(String(patch.init?.body))).toEqual({ target_date: '2026-10-01' })
  })
})

describe('releases without a date', () => {
  it('sit in the tray; dropped on the timeline they get their release date', async () => {
    const { container, calls } = setup({ routes: { 'PATCH /api/versions/3': { id: 3 } } })
    await editMode()
    const group = [...container.querySelectorAll('.rm-tray-group')].find((g) => g.textContent?.includes('Releases without a date · 1'))!
    expect(group.textContent).toContain('◆Someday')
    const chip = [...group.querySelectorAll('.rm-rchip')].find((c) => c.textContent?.includes('Someday'))!
    fireEvent.pointerDown(chip, { clientX: 50, clientY: 50, button: 0 })
    fireEvent.pointerMove(window, { clientX: 0, clientY: 0 })
    fireEvent.pointerUp(window)
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
    const patch = calls.find((c) => c.method === 'PATCH')!
    expect(patch.url).toBe('/api/versions/3')
    expect(JSON.parse(String(patch.init?.body))).toEqual({ release_date: '2026-10-01' })
  })
  it('a click opens a date dialog (keyboard, touch)', async () => {
    const { calls } = setup({ routes: { 'PATCH /api/versions/3': { id: 3 } } })
    await editMode()
    fireEvent.click(screen.getByRole('button', { name: /Someday/ }))
    const dialog = screen.getByRole('dialog', { name: 'Release date of Someday' })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
    const patch = calls.find((c) => c.method === 'PATCH')!
    expect(patch.url).toBe('/api/versions/3')
    expect(JSON.parse(String(patch.init?.body))).toEqual({ release_date: '2026-11-30' })
  })
  it('readers see them, but cannot drag them', async () => {
    const { container } = setup({ data: roadmapProject('viewer') })
    await screen.findByRole('heading', { name: 'Roadmap' })
    const chip = container.querySelector('.rm-rchip')!
    expect(chip.tagName).toBe('SPAN')
    expect(chip.classList.contains('draggable')).toBe(false)
    expect(container.querySelector('.rm-tray .muted')).toBeNull()
  })
})

describe('roadmap interactions', () => {
  it('Escape cancels a drag; the click on releasing the button opens nothing', async () => {
    const { container, calls } = setup()
    await editMode()
    const b = bar(/^Checkout & payments/)
    fireEvent.pointerDown(b, { clientX: 300, button: 0 })
    fireEvent.pointerMove(window, { clientX: 300 + 4.8 * 10 })
    expect(container.querySelector('.rm-draglabel')?.textContent).toBe('19 Nov 2026 – 4 Feb 2027')
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(container.querySelector('.rm-draglabel')).toBeNull()
    expect(b.getAttribute('aria-label')).toBe('Checkout & payments, 9 Nov 2026 – 25 Jan 2027')
    fireEvent.pointerUp(window)
    fireEvent.click(b)
    expect(screen.getByTestId('search').textContent).toBe('')
    // a release flag dragged and cancelled over the release row does not open "New release"
    const flag = [...container.querySelectorAll('.rm-flag')].find((f) => f.textContent?.includes('1.1'))!
    fireEvent.pointerDown(flag, { clientX: 200, button: 0 })
    fireEvent.pointerMove(window, { clientX: 260 })
    fireEvent.keyDown(window, { key: 'Escape' })
    fireEvent.pointerUp(window)
    fireEvent.click(container.querySelector('.rm-rel')!)
    expect(screen.queryByRole('form', { name: 'New release' })).toBeNull()
    expect(calls.some((c) => c.method === 'PATCH')).toBe(false)
    // later clicks work again
    await new Promise((r) => setTimeout(r, 0))
    fireEvent.click(b)
    expect(screen.getByTestId('search').textContent).toBe('?issue=WEB-18')
  })

  it('a few pixels of jitter during a click neither move the bar nor save', async () => {
    localStorage.setItem('roadmap.zoom', 'year') // 0.6 px per day: 3 px would be 5 days
    const { calls } = setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
    expect(screen.getByRole('button', { name: 'Year' }).getAttribute('aria-pressed')).toBe('true')
    const b = bar(/^Checkout & payments/)
    fireEvent.pointerDown(b, { clientX: 300, button: 0 })
    fireEvent.pointerMove(window, { clientX: 303 })
    expect(b.getAttribute('aria-label')).toBe('Checkout & payments, 9 Nov 2026 – 25 Jan 2027')
    fireEvent.pointerUp(window)
    fireEvent.click(b)
    expect(screen.getByTestId('search').textContent).toBe('?issue=WEB-18')
    expect(calls.some((c) => c.method === 'PATCH')).toBe(false)
  })

  it('remembers the zoom level, and still works when storage is blocked', async () => {
    const { unmount } = setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
    expect(screen.getByRole('button', { name: 'Months' }).getAttribute('aria-pressed')).toBe('true')
    fireEvent.click(screen.getByRole('button', { name: 'Quarters' }))
    expect(localStorage.getItem('roadmap.zoom')).toBe('quarters')
    expect(screen.getByText('Q4')).toBeTruthy()
    unmount()
    const get = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('blocked') })
    const set = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('blocked') })
    try {
      setup()
      await screen.findByRole('heading', { name: 'Roadmap' })
      expect(screen.getByRole('button', { name: 'Months' }).getAttribute('aria-pressed')).toBe('true')
      fireEvent.click(screen.getByRole('button', { name: 'Year' }))
      expect(screen.getByRole('button', { name: 'Year' }).getAttribute('aria-pressed')).toBe('true')
    } finally {
      get.mockRestore()
      set.mockRestore()
    }
  })

  it('shows a dragged date at once and puts it back when the server refuses it', async () => {
    const { container, calls } = setup({ routes: { 'PATCH /api/issues/WEB-22': new Response(JSON.stringify({ error: 'forbidden', message: 'no' }), { status: 403 }) } })
    await editMode()
    // hold the PATCH until the optimistic state has been checked
    let answer = () => {}
    const gate = new Promise<void>((r) => { answer = r })
    const fetchStub = globalThis.fetch
    vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === 'PATCH') await gate
      return fetchStub(input, init)
    })
    const gets = () => calls.filter((c) => c.method === 'GET' && c.url === '/api/projects/WEB/issues').length
    const before = gets()
    const dia = () => container.querySelector('.rm-dia[data-epic="WEB-22"]')!
    fireEvent.pointerDown(dia(), { clientX: 100, button: 0 })
    fireEvent.pointerMove(window, { clientX: 100 - 4.8 * 14 })
    fireEvent.pointerUp(window)
    // optimistic: the new date shows before the server answers
    await waitFor(() => expect(dia().getAttribute('aria-label')).toBe('Blog migration, 1 Mar 2027'))
    answer()
    await waitFor(() => expect(gets()).toBeGreaterThan(before))
    await waitFor(() => expect(dia().getAttribute('aria-label')).toBe('Blog migration, 15 Mar 2027'))
  })

  it('dragging a target taken from the version makes it the epic\'s own', async () => {
    const inherited = { ...EPICS[3]!, id: 26, key: 'WEB-26', title: 'Mobile app', version_id: 2 } // 1.1: 31 Jan 2027
    const { container, calls } = setup({
      issues: [...EPICS, inherited],
      routes: { 'PATCH /api/issues/WEB-26': (init: RequestInit | undefined) => ({ ...inherited, ...JSON.parse(String(init?.body)) }) },
    })
    await editMode()
    const dia = container.querySelector('.rm-dia[data-epic="WEB-26"]')!
    expect(dia.getAttribute('aria-label')).toBe('Mobile app, 31 Jan 2027')
    fireEvent.pointerEnter(dia, { pointerType: 'mouse' })
    expect(screen.getByRole('tooltip').textContent).toContain('from version 1.1')
    fireEvent.pointerDown(dia, { clientX: 100, button: 0 })
    fireEvent.pointerMove(window, { clientX: 100 + 4.8 * 7 })
    fireEvent.pointerUp(window)
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
    const patch = calls.find((c) => c.method === 'PATCH')!
    expect([patch.url, JSON.parse(String(patch.init?.body))]).toEqual(['/api/issues/WEB-26', { target_date: '2027-02-07' }])
  })

  it('the tooltip opens above its row near the bottom of the window', async () => {
    const { container } = setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
    const time = container.querySelector('.rm-time') as HTMLElement
    // the timeline starts 600 px down a 768 px window: no room below the second row
    vi.spyOn(time, 'getBoundingClientRect').mockReturnValue({ x: 0, y: 600, left: 0, top: 600, right: 800, bottom: 900, width: 800, height: 300, toJSON: () => ({}) })
    expect(window.innerHeight).toBe(768)
    fireEvent.pointerEnter(bar(/^Checkout & payments/), { pointerType: 'mouse' })
    expect(screen.getByRole('tooltip').className).toContain('above')
  })

  it('Escape closes the "New release" popover without creating anything', async () => {
    const { container, calls } = setup()
    await editMode()
    fireEvent.click(container.querySelector('.rm-rel')!, { clientX: 0 })
    const form = screen.getByRole('form', { name: 'New release' })
    fireEvent.keyDown(screen.getByPlaceholderText('1.2'), { key: 'Escape' })
    expect(form.isConnected).toBe(false)
    expect(calls.some((c) => c.method === 'POST')).toBe(false)
  })

  it('"C" (the create event) opens the new issue dialog for editors only', async () => {
    setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
    window.dispatchEvent(new CustomEvent(APP_EVENTS.createIssue))
    expect(await screen.findByText('New issue')).toBeTruthy()
  })

  it('"C" does nothing for viewers', async () => {
    setup({ data: roadmapProject('viewer') })
    await screen.findByRole('heading', { name: 'Roadmap' })
    window.dispatchEvent(new CustomEvent(APP_EVENTS.createIssue))
    await new Promise((r) => setTimeout(r, 20))
    expect(screen.queryByText('New issue')).toBeNull()
  })
})

describe('roadmap empty states', () => {
  it('no epic type: hint with a link to the issue types (owners)', async () => {
    setup({ data: roadmapProject('owner', false) })
    expect(await screen.findByText('No epic type set up')).toBeTruthy()
    expect(screen.getByRole('link', { name: 'Go to issue types' }).getAttribute('href')).toBe('/p/WEB/settings?tab=types')
  })
  it('no epic type: members get no link', async () => {
    setup({ data: roadmapProject('member', false) })
    expect(await screen.findByText('No epic type set up')).toBeTruthy()
    expect(screen.queryByRole('link', { name: 'Go to issue types' })).toBeNull()
  })
  it('no epics yet, but releases: the timeline with the release flags', async () => {
    const { container } = setup({ issues: [EPICS[4]!] })
    expect(await screen.findByText('No epics yet')).toBeTruthy()
    expect(screen.getAllByRole('button', { name: /New epic/ }).length).toBeGreaterThan(0)
    expect([...container.querySelectorAll('.rm-flag')].map((x) => x.textContent)).toEqual(['◆ 0.9 2 Nov', '◆ 1.1 31 Jan'])
  })
  it('no epics and no releases: the empty page', async () => {
    const { container } = setup({ issues: [EPICS[4]!], data: { ...roadmapProject(), versions: [] } })
    expect(await screen.findByText('An epic collects issues into a larger piece of work. With a target date it appears on the roadmap.')).toBeTruthy()
    expect(container.querySelector('.rm')).toBeNull()
  })
  it('no epic with a date: message on the timeline, epics in the tray', async () => {
    const { container } = setup({ issues: [EPICS[3]!] })
    expect(await screen.findByText('No epic has a date yet.')).toBeTruthy()
    expect(container.querySelector('.rm-tray')?.textContent).toContain('Newsletter & CRM')
  })
})

describe('roadmap on phones', () => {
  it('lists the epics grouped by target month, without timeline', async () => {
    vi.stubGlobal('matchMedia', (q: string) => ({ matches: q.includes('max-width: 820px'), media: q, addEventListener() {}, removeEventListener() {} }))
    const { container } = setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
    expect(container.querySelector('.rm-bar')).toBeNull()
    expect([...container.querySelectorAll('.rm-group h3')].map((h) => h.textContent)).toEqual(['January 2027', 'March 2027', 'No dates'])
    fireEvent.click(screen.getByRole('button', { name: /Blog migration/ }))
    expect(screen.getByTestId('search').textContent).toBe('?issue=WEB-22')
  })
})
