// @vitest-environment jsdom
import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Route, Routes, useLocation } from 'react-router'
import { mockFetch, renderWithProviders } from '../../test/render'
import RoadmapRoute from './RoadmapPage'
import { EPICS, roadmapProject } from './testData'

let print: ReturnType<typeof vi.fn>

function Probe() {
  return <div data-testid="search">{useLocation().search}</div>
}

/** The roadmap at /p/WEB/roadmap with the given query; returns the preview after "Export PDF". */
async function openPreview(query = '', name = 'Website Relaunch – Roadmap') {
  renderWithProviders(<Routes><Route path="/p/:key/roadmap" element={<><RoadmapRoute /><Probe /></>} /></Routes>, { route: `/p/WEB/roadmap${query}` })
  fireEvent.click(await screen.findByRole('button', { name: 'Export PDF' }))
  return screen.getByRole('dialog', { name })
}
const search = () => new URLSearchParams(screen.getByTestId('search').textContent ?? '')

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date(2026, 10, 30, 12))
  vi.stubGlobal('EventSource', class { onmessage = null; close() {} })
  print = vi.fn()
  vi.stubGlobal('print', print)
  const f = mockFetch({
    'GET /api/projects/WEB': roadmapProject('viewer'),
    'GET /api/projects/WEB/issues': EPICS,
    'GET /api/theme': { app_name: 'Acme Plan', accent: '#5b5bd6', logo_url: null },
  })
  vi.stubGlobal('fetch', f.fn)
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  document.body.classList.remove('rm-printing')
})

describe('PDF export', () => {
  it('customer version of what the roadmap shows: timeline only, titles with %, no keys or status', async () => {
    const view = await openPreview()
    expect(document.body.classList.contains('rm-printing')).toBe(true)
    expect(view.querySelector('h1')?.textContent).toBe('Website Relaunch – Roadmap')
    expect(view.querySelector('.rmp-head .sub')?.textContent).toBe('As of 30 Nov 2026 · October 2026 to April 2027')
    expect(await within(view).findByText('Acme Plan')).toBeTruthy()
    // no left column, no keys, no status
    expect(view.querySelector('.rmp-side')).toBeNull()
    expect(view.querySelector('.rmp-sheet')?.textContent).not.toMatch(/WEB-\d+/)
    expect(view.querySelector('.rmp-sheet')?.textContent).not.toContain('Doing')
    // bars with title and progress in percent; milestone with title and date
    expect(view.querySelector('.rmp-bar')?.textContent).toBe('Checkout & payments57 %')
    expect(view.querySelector('.rmp-dlabel')?.textContent).toBe('Blog migration15 Mar')
    // done epics are left out (as on the roadmap)
    expect(view.textContent).not.toContain('Hero & home page redesign')
    // releases and the today line with date
    expect([...view.querySelectorAll('.rmp-flag')].map((f) => f.textContent)).toEqual(['◆ 0.9 2 Nov', '◆ 1.1 31 Jan'])
    expect(view.querySelector('.rmp-todayrow span')?.textContent).toBe('Today · 30 Nov')
    expect(view.querySelector('.rmp-foot')?.textContent).toContain('darker part = progress')
    expect(view.querySelector('style')?.textContent).toContain('size: A4 landscape')
    // the options sit in the preview: nothing printed before asking
    const checks = within(view).getAllByRole('checkbox').map((c) => [c.parentElement!.textContent, (c as HTMLInputElement).checked])
    expect(checks).toEqual([['Progress', true], ['Today line', true], ['Details (list, issue keys, status)', false]])
    expect(print).not.toHaveBeenCalled()
    fireEvent.click(within(view).getByRole('button', { name: 'Print / save as PDF' }))
    expect(print).toHaveBeenCalledTimes(1)
    fireEvent.click(within(view).getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('dialog', { name: 'Website Relaunch – Roadmap' })).toBeNull()
    expect(document.body.classList.contains('rm-printing')).toBe(false)
  })

  it('the preview takes the focus; Escape closes it and focus returns to "Export PDF"', async () => {
    const view = await openPreview()
    expect(view.getAttribute('aria-modal')).toBe('true')
    expect(document.activeElement).toBe(within(view).getByRole('button', { name: 'Print / save as PDF' }))
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(screen.queryByRole('dialog', { name: 'Website Relaunch – Roadmap' })).toBeNull()
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Export PDF' }))
  })

  it('a period over 15 months is shown in quarters', async () => {
    const view = await openPreview('?from=2026-01&to=2027-06')
    expect([...view.querySelectorAll('.rmp-months span')].map((x) => x.textContent)).toEqual(['Q1 2026', 'Q2', 'Q3', 'Q4', 'Q1 2027', 'Q2'])
  })

  it('leaves out epics, releases and the today line outside the period', async () => {
    const view = await openPreview('?from=2027-02&to=2027-04')
    expect(view.querySelector('.rmp-head .sub')?.textContent).toBe('As of 30 Nov 2026 · February 2027 to April 2027')
    expect([...view.querySelectorAll('.rmp-months span')].map((x) => x.textContent)).toEqual(['Feb 2027', 'Mar', 'Apr'])
    // Checkout & payments ends in January; only the milestone in March is left
    expect(view.querySelectorAll('.rmp-row')).toHaveLength(1)
    expect(view.querySelector('.rmp-dlabel')?.textContent).toBe('Blog migration15 Mar')
    expect(view.querySelectorAll('.rmp-flag')).toHaveLength(0)
    expect(view.querySelector('.rmp-today')).toBeNull()
  })

  it('details version and the other options go into the URL; the title is edited in the preview', async () => {
    const view = await openPreview('?status=all&hiderel=1,2')
    fireEvent.click(within(view).getByLabelText('Details (list, issue keys, status)'))
    fireEvent.click(within(view).getByLabelText('Today line'))
    const title = within(view).getByRole('textbox', { name: 'Title' })
    fireEvent.change(title, { target: { value: 'Internal plan' } })
    fireEvent.blur(title)
    const p = search()
    expect([p.get('details'), p.get('today'), p.get('title'), p.get('progress')]).toEqual(['1', '0', 'Internal plan', null])
    const sheet = screen.getByRole('dialog', { name: 'Internal plan' })
    const sides = [...sheet.querySelectorAll('.rmp-side')]
    expect(sides.map((s) => s.querySelector('.issue-key')?.textContent)).toEqual(['WEB-24', 'WEB-18', 'WEB-22'])
    expect(sides[1]!.textContent).toContain('Doing')
    expect(sides[1]!.textContent).toContain('4 of 7')
    expect(sheet.querySelector('.rmp-row:nth-child(2) .rmp-bar')?.textContent).toBe('Checkout & payments4/7')
    expect(sheet.querySelectorAll('.rmp-flag')).toHaveLength(0)
    expect(sheet.querySelector('.rmp-today')).toBeNull()
  })

  it('a link brings the options along', async () => {
    const view = await openPreview('?title=For%20customers&progress=0', 'For customers')
    expect(view.querySelector('h1')?.textContent).toBe('For customers')
    expect(view.querySelector('.rmp-bar')?.textContent).toBe('Checkout & payments')
    expect((within(view).getByLabelText('Progress') as HTMLInputElement).checked).toBe(false)
    // the default title again (Enter leaves the field and saves): no title in the URL
    const title = within(view).getByRole('textbox', { name: 'Title' }) as HTMLInputElement
    act(() => title.focus())
    fireEvent.change(title, { target: { value: 'Website Relaunch – Roadmap' } })
    fireEvent.keyDown(title, { key: 'Enter' })
    await waitFor(() => expect(search().get('title')).toBeNull())
  })

  it('Escape in the title field drops the edit and keeps the preview open; the next Escape closes it', async () => {
    const view = await openPreview()
    const title = within(view).getByRole('textbox', { name: 'Title' }) as HTMLInputElement
    act(() => title.focus())
    fireEvent.change(title, { target: { value: 'Draft' } })
    fireEvent.keyDown(title, { key: 'Escape' })
    expect(search().get('title')).toBeNull()
    expect(title.value).toBe('Website Relaunch – Roadmap')
    expect(screen.getByRole('dialog', { name: 'Website Relaunch – Roadmap' })).toBeTruthy()
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(screen.queryByRole('dialog', { name: 'Website Relaunch – Roadmap' })).toBeNull()
  })

  it('layout "Releases": a card per release with its epics, the rest without release; in the URL', async () => {
    const view = await openPreview()
    fireEvent.click(within(view).getByRole('button', { name: 'Releases' }))
    expect(search().get('layout')).toBe('releases')
    expect(within(view).getByRole('button', { name: 'Releases' }).getAttribute('aria-pressed')).toBe('true')
    // no progress in this layout
    expect(within(view).queryByLabelText('Progress')).toBeNull()
    const cards = [...view.querySelectorAll('.rmr-card')].map((c) => [c.querySelector('.rmr-head')?.textContent, [...c.querySelectorAll('li')].map((l) => l.textContent)])
    // 0.9 has no open epic; the epics without a release date come last
    expect(cards).toEqual([
      ['1.1January 2027', ['Checkout & payments']],
      ['Without release', ['Blog migration', 'Newsletter & CRM']],
    ])
    expect(view.querySelector('.rmr-card.next .rmr-badge')?.textContent).toBe('Next release')
    // alternating: the first above the axis, the second below
    expect(view.querySelector('.rmr-row.up')?.textContent).toContain('1.1')
    expect(view.querySelector('.rmr-row.down')?.textContent).toContain('Without release')
    expect(view.querySelector('.rmr-today')?.textContent).toBe('Today · 30 Nov')
    expect(view.querySelector('.rmp-sheet')?.textContent).not.toMatch(/WEB-\d+/)
    // here "Details" adds only the keys
    fireEvent.click(within(view).getByLabelText('Issue keys'))
    expect([...view.querySelectorAll('.rmr-card .issue-key')].map((k) => k.textContent)).toEqual(['WEB-18', 'WEB-22', 'WEB-25'])
    fireEvent.click(within(view).getByRole('button', { name: 'Timeline' }))
    expect(search().get('layout')).toBeNull()
    expect(view.querySelector('.rmr')).toBeNull()
  })

  it('layout "Releases" with a period: an epic counts for its release in it, whatever its own dates; labels colour the dots', async () => {
    const labels = [{ id: 7, project_id: 1, name: 'Shop', color: 'orange' as const }]
    const f = mockFetch({
      'GET /api/projects/WEB': { ...roadmapProject('viewer'), labels },
      // Checkout ends in December, its release 1.1 is on 31 Jan
      'GET /api/projects/WEB/issues': EPICS.map((e) => (e.id === 18 ? { ...e, target_date: '2026-12-10', label_ids: [7] } : e)),
      'GET /api/theme': { app_name: 'Acme Plan', accent: '#5b5bd6', logo_url: null },
    })
    vi.stubGlobal('fetch', f.fn)
    const view = await openPreview('?layout=releases&from=2027-01&to=2027-03')
    expect([...view.querySelectorAll('.rmr-card .rmr-head b')].map((b) => b.textContent)).toEqual(['1.1', 'Without release'])
    expect(view.querySelector('.rmr-card li i')?.className).toBe('lc-orange')
    expect(view.querySelector('.rmr-legend')?.textContent).toBe('Shop')
    // today lies before the period
    expect(view.querySelector('.rmr-today')).toBeNull()
  })

  it('layout "Releases" without any epic to show says so', async () => {
    const view = await openPreview('?layout=releases&hide=WEB-18,WEB-22,WEB-25')
    expect(view.textContent).toContain('There are no releases with epics in the chosen period.')
  })

  it('shows only what the view shows: hidden epics, narrowed releases, nothing left', async () => {
    let view = await openPreview('?hide=WEB-22')
    expect([...view.querySelectorAll('.rmp-row')].map((r) => r.textContent)).toEqual([expect.stringContaining('Checkout & payments')])
    // the automatic period follows the epics shown
    expect(view.querySelector('.rmp-head .sub')?.textContent).toBe('As of 30 Nov 2026 · October 2026 to February 2027')
    // narrowed by a hidden epic: only the release of Checkout
    expect([...view.querySelectorAll('.rmp-flag')].map((f) => f.textContent)).toEqual(['◆ 1.1 31 Jan'])
    cleanup()
    view = await openPreview('?hide=WEB-18,WEB-22&progress=0&today=0')
    expect(view.textContent).toContain('There are no epics in the chosen period.')
    const foot = view.querySelector('.rmp-foot')?.textContent ?? ''
    expect(foot).toContain('Bar: planned period')
    expect(foot).not.toMatch(/progress|release|today/)
  })
})
