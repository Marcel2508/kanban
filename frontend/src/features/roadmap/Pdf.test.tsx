// @vitest-environment jsdom
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Route, Routes } from 'react-router'
import { mockFetch, renderWithProviders } from '../../test/render'
import RoadmapRoute from './RoadmapPage'
import { EPICS, roadmapProject } from './testData'

let print: ReturnType<typeof vi.fn>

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
  renderWithProviders(<Routes><Route path="/p/:key/roadmap" element={<RoadmapRoute />} /></Routes>, { route: '/p/WEB/roadmap' })
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
  document.body.classList.remove('rm-printing')
})

async function openDialog() {
  fireEvent.click(await screen.findByRole('button', { name: 'Export PDF' }))
  return screen.getByText('Roadmap as PDF').closest('.modal') as HTMLElement
}

describe('PDF export', () => {
  it('dialog defaults: title, period from the roadmap, customer options', async () => {
    const dlg = await openDialog()
    expect((within(dlg).getByRole('textbox') as HTMLInputElement).value).toBe('Website Relaunch – Roadmap')
    expect(within(dlg).getByRole('button', { name: 'From' }).textContent).toContain('October 2026')
    expect(within(dlg).getByRole('button', { name: 'To' }).textContent).toContain('April 2027')
    const checked = within(dlg).getAllByRole('checkbox').map((c) => [c.parentElement!.textContent, (c as HTMLInputElement).checked])
    expect(checked).toEqual([
      ['Progress', true], ['Releases', true], ['Red “today” line', true], ['Done epics', false], ['Details (list, issue keys, status)', false],
    ])
  })

  it('customer version: timeline only, titles with %, no keys or status; opens the print dialog', async () => {
    const dlg = await openDialog()
    fireEvent.click(within(dlg).getByRole('button', { name: 'Create PDF' }))
    const view = screen.getByRole('dialog', { name: 'Website Relaunch – Roadmap' })
    expect(document.body.classList.contains('rm-printing')).toBe(true)
    expect(view.querySelector('h1')?.textContent).toBe('Website Relaunch – Roadmap')
    expect(view.querySelector('.rmp-head .sub')?.textContent).toBe('As of 30 Nov 2026 · October 2026 to April 2027')
    expect(await within(view).findByText('Acme Plan')).toBeTruthy()
    // no left column, no keys, no status
    expect(view.querySelector('.rmp-side')).toBeNull()
    expect(view.textContent).not.toMatch(/WEB-\d+/)
    expect(view.textContent).not.toContain('Doing')
    // bars with title and progress in percent; milestone with title and date
    expect(view.querySelector('.rmp-bar')?.textContent).toBe('Checkout & payments57 %')
    expect(view.querySelector('.rmp-dlabel')?.textContent).toBe('Blog migration15 Mar')
    // done epics are left out by default
    expect(view.textContent).not.toContain('Hero & home page redesign')
    // releases and the today line with date
    expect([...view.querySelectorAll('.rmp-flag')].map((f) => f.textContent)).toEqual(['◆ 0.9 2 Nov', '◆ 1.1 31 Jan'])
    expect(view.querySelector('.rmp-today span')?.textContent).toBe('Today · 30 Nov')
    expect(view.querySelector('.rmp-foot')?.textContent).toContain('darker part = progress')
    // A4 landscape page
    expect(view.querySelector('style')?.textContent).toContain('size: A4 landscape')
    await waitFor(() => expect(print).toHaveBeenCalledTimes(1))
    fireEvent.click(within(view).getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('dialog', { name: 'Website Relaunch – Roadmap' })).toBeNull()
    expect(document.body.classList.contains('rm-printing')).toBe(false)
  })

  it('the preview takes the focus; Escape closes it and focus returns to "Export PDF"', async () => {
    const dlg = await openDialog()
    fireEvent.click(within(dlg).getByRole('button', { name: 'Create PDF' }))
    const view = screen.getByRole('dialog', { name: 'Website Relaunch – Roadmap' })
    expect(view.getAttribute('aria-modal')).toBe('true')
    expect(document.activeElement).toBe(within(view).getByRole('button', { name: 'Print / save as PDF' }))
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(screen.queryByRole('dialog', { name: 'Website Relaunch – Roadmap' })).toBeNull()
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Export PDF' }))
  })

  it('a period over 15 months is shown in quarters', async () => {
    const dlg = await openDialog()
    fireEvent.click(within(dlg).getByRole('button', { name: 'From' }))
    fireEvent.click(screen.getByRole('option', { name: 'January 2026' }))
    fireEvent.click(within(dlg).getByRole('button', { name: 'To' }))
    fireEvent.click(screen.getByRole('option', { name: 'June 2027' }))
    fireEvent.click(within(dlg).getByRole('button', { name: 'Create PDF' }))
    const view = screen.getByRole('dialog', { name: 'Website Relaunch – Roadmap' })
    expect([...view.querySelectorAll('.rmp-months span')].map((x) => x.textContent)).toEqual(['Q1 2026', 'Q2', 'Q3', 'Q4', 'Q1 2027', 'Q2'])
  })

  it('leaves out epics, releases and the today line outside the period', async () => {
    const dlg = await openDialog()
    fireEvent.click(within(dlg).getByRole('button', { name: 'From' }))
    fireEvent.click(screen.getByRole('option', { name: 'February 2027' }))
    fireEvent.click(within(dlg).getByRole('button', { name: 'Create PDF' }))
    const view = screen.getByRole('dialog', { name: 'Website Relaunch – Roadmap' })
    expect(view.querySelector('.rmp-head .sub')?.textContent).toBe('As of 30 Nov 2026 · February 2027 to April 2027')
    expect([...view.querySelectorAll('.rmp-months span')].map((x) => x.textContent)).toEqual(['Feb 2027', 'Mar', 'Apr'])
    // Checkout & payments ends in January; only the milestone in March is left
    expect(view.querySelectorAll('.rmp-row')).toHaveLength(1)
    expect(view.querySelector('.rmp-dlabel')?.textContent).toBe('Blog migration15 Mar')
    expect(view.querySelectorAll('.rmp-flag')).toHaveLength(0)
    expect(view.querySelector('.rmp-today')).toBeNull()
  })

  it('details version: list with keys, status and counts; options switch parts off', async () => {
    const dlg = await openDialog()
    fireEvent.click(within(dlg).getByLabelText('Details (list, issue keys, status)'))
    fireEvent.click(within(dlg).getByLabelText('Done epics'))
    fireEvent.click(within(dlg).getByLabelText('Releases'))
    fireEvent.click(within(dlg).getByLabelText('Red “today” line'))
    fireEvent.change(within(dlg).getByRole('textbox'), { target: { value: 'Internal plan' } })
    fireEvent.click(within(dlg).getByRole('button', { name: 'Create PDF' }))
    const view = screen.getByRole('dialog', { name: 'Internal plan' })
    const sides = [...view.querySelectorAll('.rmp-side')]
    expect(sides.map((s) => s.querySelector('.issue-key')?.textContent)).toEqual(['WEB-24', 'WEB-18', 'WEB-22'])
    expect(sides[1]!.textContent).toContain('Doing')
    expect(sides[1]!.textContent).toContain('4 of 7')
    expect(view.querySelector('.rmp-row:nth-child(2) .rmp-bar')?.textContent).toBe('Checkout & payments4/7')
    expect(view.querySelectorAll('.rmp-flag')).toHaveLength(0)
    expect(view.querySelector('.rmp-today')).toBeNull()
  })
})
