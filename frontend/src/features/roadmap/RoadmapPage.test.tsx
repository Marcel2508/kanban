// @vitest-environment jsdom
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Route, Routes, useLocation } from 'react-router'
import type { Issue, ProjectData } from '../../api'
import { mockFetch, renderWithProviders } from '../../test/render'
import RoadmapRoute from './RoadmapPage'
import { EPICS, roadmapProject } from './testData'

function Probe() {
  const loc = useLocation()
  return <div data-testid="search">{loc.search}</div>
}

function setup({ data = roadmapProject(), issues = EPICS }: { data?: ProjectData; issues?: Issue[] } = {}) {
  const f = mockFetch({
    'GET /api/projects/WEB': data,
    'GET /api/projects/WEB/issues': issues,
    'PATCH /api/issues/WEB-18': (init: RequestInit | undefined) => ({ ...EPICS[0], ...JSON.parse(String(init?.body)) }),
    'PATCH /api/issues/WEB-22': (init: RequestInit | undefined) => ({ ...EPICS[1], ...JSON.parse(String(init?.body)) }),
    'PATCH /api/issues/WEB-25': (init: RequestInit | undefined) => ({ ...EPICS[3], ...JSON.parse(String(init?.body)) }),
    'PATCH /api/versions/2': { id: 2 },
    'POST /api/projects/WEB/versions': { id: 9, name: '1.2' },
  })
  vi.stubGlobal('fetch', f.fn)
  const r = renderWithProviders(
    <Routes><Route path="/p/:key/roadmap" element={<><RoadmapRoute /><Probe /></>} /></Routes>,
    { route: '/p/WEB/roadmap' },
  )
  return { ...r, calls: f.calls }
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
    await screen.findByRole('heading', { name: 'Roadmap' })
    const checkout = bar(/^Checkout & payments, 9 Nov 2026 – 25 Jan 2027/)
    expect(checkout.className).toContain('rm-bar')
    expect(bar(/^Blog migration, 15 Mar 2027/).className).toContain('rm-dia')
    expect(bar(/^Hero & home page redesign/).className).toContain('done')
    // left column with keys, status and progress
    expect(screen.getByText('WEB-18')).toBeTruthy()
    expect(screen.getByText('4 of 7')).toBeTruthy()
    // the plain task is no epic
    expect(screen.queryByText('A plain task')).toBeNull()
    // tray: epics without target
    const tray = container.querySelector('.rm-tray')!
    expect(tray.textContent).toContain('No target date · 1')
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

  it('hides done epics with the status filter', async () => {
    setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
    fireEvent.click(screen.getByRole('button', { name: 'Status' }))
    fireEvent.click(screen.getByRole('option', { name: 'Open only' }))
    expect(screen.queryAllByRole('button', { name: /^Hero & home page redesign/ })).toHaveLength(0)
    expect(bar(/^Checkout & payments/)).toBeTruthy()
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
    await screen.findByRole('heading', { name: 'Roadmap' })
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

  it('dragging a bar moves start and target together', async () => {
    const { container, calls } = setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
    const b = container.querySelector('.rm-bar[data-epic="WEB-18"]')!
    fireEvent.pointerDown(b, { clientX: 300, button: 0 })
    fireEvent.pointerMove(window, { clientX: 300 - 4.8 * 9 })
    fireEvent.pointerUp(window)
    await waitFor(() => expect(calls.filter((c) => c.method === 'PATCH')).toHaveLength(1))
    expect(JSON.parse(String(calls.find((c) => c.method === 'PATCH')!.init?.body))).toEqual({ start_date: '2026-10-31', target_date: '2027-01-16' })
  })

  it('the start edge stops at the target; a milestone moves its target', async () => {
    const { container, calls } = setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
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
    await screen.findByRole('heading', { name: 'Roadmap' })
    const dia = container.querySelector('.rm-dia[data-epic="WEB-22"]')!
    fireEvent.pointerDown(dia, { clientX: 100, button: 0 })
    fireEvent.pointerMove(window, { clientX: 100 - 4.8 * 14 })
    fireEvent.pointerUp(window)
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
    const patch = calls.find((c) => c.method === 'PATCH')!
    expect([patch.url, JSON.parse(String(patch.init?.body))]).toEqual(['/api/issues/WEB-22', { target_date: '2027-03-01', start_date: null }])
  })

  it('viewers read only: no handles, no dragging, no release creation', async () => {
    const { container, calls } = setup({ data: roadmapProject('viewer') })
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
    expect(tip.textContent).toContain('9 Nov 2026 – 25 Jan 2027')
    expect(tip.textContent).toContain('1.1 (31 Jan 2027)')
    expect(tip.textContent).toContain('4 of 7 issues done')
    expect(tip.textContent).toContain('Doing')
  })

  it('a click into the release row creates a version', async () => {
    const { container, calls } = setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
    fireEvent.click(container.querySelector('.rm-rel')!, { clientX: 0 })
    const form = screen.getByRole('form', { name: 'New release' })
    // jsdom has no layout: the click lands on the first day of the range
    expect((form.querySelector('input[type=date]') as HTMLInputElement).value).toBe('2026-10-01')
    fireEvent.change(screen.getByPlaceholderText('1.2'), { target: { value: '1.2' } })
    fireEvent.submit(form)
    await waitFor(() => expect(calls.some((c) => c.method === 'POST')).toBe(true))
    expect(JSON.parse(String(calls.find((c) => c.method === 'POST')!.init?.body))).toEqual({ name: '1.2', release_date: '2026-10-01' })
  })

  it('dragging a release flag changes its release date', async () => {
    const { container, calls } = setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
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
    await screen.findByRole('heading', { name: 'Roadmap' })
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
  it('no epics yet', async () => {
    setup({ issues: [EPICS[4]!] })
    expect(await screen.findByText('No epics yet')).toBeTruthy()
    expect(screen.getAllByRole('button', { name: /New epic/ }).length).toBeGreaterThan(0)
  })
  it('no epic with a date: message on the timeline, epics in the tray', async () => {
    const { container } = setup({ issues: [EPICS[3]!] })
    expect(await screen.findByText('No epic has a target date yet.')).toBeTruthy()
    expect(container.querySelector('.rm-tray')?.textContent).toContain('Newsletter & CRM')
  })
})

describe('roadmap on phones', () => {
  it('lists the epics grouped by target month, without timeline', async () => {
    vi.stubGlobal('matchMedia', (q: string) => ({ matches: q.includes('max-width: 820px'), media: q, addEventListener() {}, removeEventListener() {} }))
    const { container } = setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
    expect(container.querySelector('.rm-bar')).toBeNull()
    expect([...container.querySelectorAll('.rm-group h3')].map((h) => h.textContent)).toEqual(['November 2026', 'January 2027', 'March 2027', 'No target date'])
    fireEvent.click(screen.getByRole('button', { name: /Blog migration/ }))
    expect(screen.getByTestId('search').textContent).toBe('?issue=WEB-22')
  })
})
