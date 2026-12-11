// @vitest-environment jsdom
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { Route, Routes, useLocation } from 'react-router'
import type { Label } from '../../api'
import { mockFetch, renderWithProviders } from '../../test/render'
import RoadmapRoute from './RoadmapPage'
import { EPICS, roadmapProject } from './testData'

const copied = vi.hoisted(() => ({ text: '' }))
vi.mock('../../lib/clipboard', () => ({ copyText: async (s: string) => { copied.text = s; return true } }))

const LABELS: Label[] = [
  { id: 10, project_id: 1, name: 'internal', color: 'red' },
  { id: 11, project_id: 1, name: 'Customer A', color: 'blue' },
]
// Checkout (version 1.1) is for customer A, the blog migration internal
const ISSUES = EPICS.map((i) => (i.key === 'WEB-18' ? { ...i, label_ids: [11] } : i.key === 'WEB-22' ? { ...i, label_ids: [10] } : i))

function Probe() {
  return <div data-testid="search">{useLocation().search}</div>
}
const search = () => new URLSearchParams(screen.getByTestId('search').textContent ?? '')

function setup(query = '', role: 'viewer' | 'member' = 'viewer', routes: Parameters<typeof mockFetch>[0] = {}) {
  const data = { ...roadmapProject(role), labels: LABELS }
  vi.stubGlobal('fetch', mockFetch({ 'GET /api/projects/WEB': data, 'GET /api/projects/WEB/issues': ISSUES, ...routes }).fn)
  return renderWithProviders(
    <Routes><Route path="/p/:key/roadmap" element={<><RoadmapRoute /><Probe /></>} /></Routes>,
    { route: `/p/WEB/roadmap${query}` },
  )
}
const sideTitles = (c: HTMLElement) => [...c.querySelectorAll('.rm-srow .t')].map((x) => x.textContent)
const flags = (c: HTMLElement) => [...c.querySelectorAll('.rm-flag')].map((x) => x.textContent?.split(' ')[1])
const pick = async (pill: string | RegExp, option: string | RegExp) => {
  fireEvent.click(screen.getByRole('button', { name: pill }))
  fireEvent.click(await screen.findByRole('option', { name: option }))
  fireEvent.keyDown(document.activeElement ?? window, { key: 'Escape' })
}

/** The roadmap loaded, with "Edit" switched on (dates can be changed only then). */
async function editMode() {
  await screen.findByRole('heading', { name: 'Roadmap' })
  fireEvent.click(screen.getByRole('button', { name: 'Edit' }))
}

beforeEach(() => {
  copied.text = ''
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date(2026, 10, 30, 12))
  vi.stubGlobal('EventSource', class { onmessage = null; close() {} })
  localStorage.clear()
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('roadmap filters', () => {
  it('labels: "without" leaves out the internal epic, its releases follow the epics shown; all in the URL', async () => {
    const { container } = setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
    expect(sideTitles(container)).toEqual(['Checkout & payments', 'Blog migration'])
    expect(flags(container)).toEqual(['0.9', '1.1'])
    await pick('Without label', /internal/)
    expect(search().get('without')).toBe('10')
    expect(sideTitles(container)).toEqual(['Checkout & payments'])
    // narrowed: only the release of the epics shown (Checkout → 1.1)
    expect(flags(container)).toEqual(['1.1'])
    expect(screen.getByRole('button', { name: 'Without label' }).textContent).toContain('Without label: internal')
    expect(screen.getByRole('button', { name: 'Releases' }).textContent).toContain('Releases: 1 of 2')
    // switch 0.9 on by hand
    await pick('Releases', /0\.9/)
    expect(search().get('showrel')).toBe('1')
    expect(flags(container)).toEqual(['0.9', '1.1'])
  })

  it('"with" keeps the epics with one of the labels; a link restores the view', async () => {
    const { container } = setup('?with=11&status=all')
    await screen.findByRole('heading', { name: 'Roadmap' })
    expect(sideTitles(container)).toEqual(['Checkout & payments'])
    expect(screen.getByRole('button', { name: 'With label' }).textContent).toContain('With label: Customer A')
    expect(screen.getByRole('button', { name: 'Status' }).textContent).toContain('Open + done')
  })

  it('hides single epics; "n hidden" shows them again', async () => {
    const { container } = setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
    fireEvent.click(screen.getByRole('button', { name: 'Hide “Blog migration”' }))
    expect(search().get('hide')).toBe('WEB-22')
    expect(sideTitles(container)).toEqual(['Checkout & payments'])
    await pick('1 hidden', /Show all again/)
    expect(search().get('hide')).toBeNull()
    expect(sideTitles(container)).toEqual(['Checkout & payments', 'Blog migration'])
  })

  it('period: "from now" and a fixed period; epics outside are left out', async () => {
    const { container } = setup()
    await screen.findByRole('heading', { name: 'Roadmap' })
    await pick(/Period/, 'From now, 3 months')
    expect(search().get('next')).toBe('3')
    // Nov–Jan: the blog milestone (March) is outside
    expect(sideTitles(container)).toEqual(['Checkout & payments'])
    expect([...container.querySelectorAll('.rm-mlabel')].map((m) => m.textContent)).toEqual(['Nov 2026', 'Dec', 'Jan 2027'])
    fireEvent.click(screen.getByRole('button', { name: 'Period' }))
    fireEvent.click(await screen.findByRole('option', { name: 'Fixed period …' }))
    const dlg = screen.getByRole('dialog', { name: 'Fixed period' })
    fireEvent.click(within(dlg).getByRole('button', { name: 'From' }))
    fireEvent.click(screen.getByRole('option', { name: 'February 2027' }))
    fireEvent.click(within(dlg).getByRole('button', { name: 'To' }))
    fireEvent.click(screen.getByRole('option', { name: 'April 2027' }))
    fireEvent.click(within(dlg).getByRole('button', { name: 'Apply' }))
    expect([search().get('from'), search().get('to'), search().get('next')]).toEqual(['2027-02', '2027-04', null])
    expect(sideTitles(container)).toEqual(['Blog migration'])
    expect(screen.getByRole('button', { name: 'Period' }).textContent).toContain('February 2027 – April 2027')
  })

  it('reset clears filters and period, keeps the PDF options; opening an epic keeps the filters', async () => {
    const { container } = setup('?without=10&next=6&title=Customers')
    await screen.findByRole('heading', { name: 'Roadmap' })
    fireEvent.click(container.querySelector('.rm-srow')!)
    expect(search().get('issue')).toBe('WEB-18')
    expect(search().get('without')).toBe('10')
    fireEvent.click(screen.getByRole('button', { name: 'Reset' }))
    await waitFor(() => expect(search().get('without')).toBeNull())
    expect([search().get('next'), search().get('title'), search().get('issue')]).toEqual([null, 'Customers', 'WEB-18'])
    expect(screen.queryByRole('button', { name: 'Reset' })).toBeNull()
  })

  it('copies a link to the view, without the open epic', async () => {
    setup('?without=10&issue=WEB-18')
    await screen.findByRole('heading', { name: 'Roadmap' })
    fireEvent.click(screen.getByRole('button', { name: /Copy link/ }))
    await waitFor(() => expect(copied.text).toBe(`${window.location.origin}/p/WEB/roadmap?without=10`))
  })

  it('a release created in a narrowed view is shown', async () => {
    const { container } = setup('?without=10', 'member', { 'POST /api/projects/WEB/versions': { id: 9, name: '1.2', release_date: '2026-12-10' } })
    await editMode()
    expect(flags(container)).toEqual(['1.1'])
    fireEvent.click(container.querySelector('.rm-rel')!, { clientX: 0 })
    fireEvent.change(screen.getByPlaceholderText('1.2'), { target: { value: '1.2' } })
    fireEvent.submit(screen.getByRole('form', { name: 'New release' }))
    await waitFor(() => expect(search().get('showrel')).toBe('9'))
  })

  it('hidden keys of epics not shown anyway narrow nothing; "n hidden" brings back one epic', async () => {
    const { container } = setup('?hide=WEB-99,WEB-24')
    await screen.findByRole('heading', { name: 'Roadmap' })
    // WEB-99 doesn't exist, WEB-24 is done (open only): all release flags, no "hidden" pill
    expect(flags(container)).toEqual(['0.9', '1.1'])
    expect(screen.queryByRole('button', { name: /hidden/ })).toBeNull()
    cleanup()
    setup('?hide=WEB-18,WEB-22')
    await screen.findByRole('heading', { name: 'Roadmap' })
    await pick('2 hidden', /Blog migration/)
    expect(search().get('hide')).toBe('WEB-18')
    expect(screen.getByRole('button', { name: '1 hidden' })).toBeTruthy()
  })

  it('a label is switched off again; the last one leaves no parameter', async () => {
    setup('?without=10,11')
    await screen.findByRole('heading', { name: 'Roadmap' })
    await pick('Without label', /internal/)
    expect(search().get('without')).toBe('11')
    expect(screen.getByRole('button', { name: 'Without label' }).textContent).toContain('Without label: Customer A')
    await pick('Without label', /Customer A/)
    expect(search().get('without')).toBeNull()
    expect(screen.getByRole('button', { name: 'Without label' }).classList.contains('active')).toBe(false)
  })

  it('labels and versions deleted since the link was made filter nothing', async () => {
    const { container } = setup('?with=99&version=42')
    await screen.findByRole('heading', { name: 'Roadmap' })
    expect(sideTitles(container)).toEqual(['Checkout & payments', 'Blog migration'])
    expect(screen.getByRole('button', { name: 'Reset' })).toBeTruthy() // the link can still be cleaned up
  })

  it('a chosen period is shown exactly, whatever the zoom; a fixed one can be changed again', async () => {
    localStorage.setItem('roadmap.zoom', 'quarters')
    const { container } = setup('?from=2026-12&to=2027-02')
    await screen.findByRole('heading', { name: 'Roadmap' })
    // Dec–Feb: no other quarter months around it; Checkout (Nov–Jan) reaches in, the March milestone not
    expect([...container.querySelectorAll('.rm-mlabel')].map((m) => m.textContent)).toEqual(['Q4 2026', 'Q1 2027'])
    expect(sideTitles(container)).toEqual(['Checkout & payments'])
    expect(container.querySelector('.rm-bar')?.classList.contains('clip-l')).toBe(true)
    fireEvent.click(screen.getByRole('button', { name: 'Period' }))
    fireEvent.click(await screen.findByRole('option', { name: 'Fixed period …' }))
    const dlg = screen.getByRole('dialog', { name: 'Fixed period' })
    expect(within(dlg).getByRole('button', { name: 'From' }).textContent).toContain('December 2026')
    // a "from" after "to" moves "to" along
    fireEvent.click(within(dlg).getByRole('button', { name: 'From' }))
    fireEvent.click(screen.getByRole('option', { name: 'August 2027' }))
    expect(within(dlg).getByRole('button', { name: 'To' }).textContent).toContain('August 2027')
    fireEvent.click(within(dlg).getByRole('button', { name: 'Cancel' }))
    expect([search().get('from'), search().get('to')]).toEqual(['2026-12', '2027-02'])
  })

  it('on phones: the list follows the filters, the tray stays with a period', async () => {
    vi.stubGlobal('matchMedia', (q: string) => ({ matches: q.includes('max-width: 820px'), media: q, addEventListener() {}, removeEventListener() {} }))
    const { container } = setup('?next=3&hide=WEB-18')
    await screen.findByRole('heading', { name: 'Roadmap' })
    expect([...container.querySelectorAll('.rm-group h3')].map((h) => h.textContent)).toEqual(['No dates'])
    expect(container.querySelector('.rm-hide')).toBeNull()
    expect(screen.getByRole('button', { name: '1 hidden' })).toBeTruthy()
  })
})
