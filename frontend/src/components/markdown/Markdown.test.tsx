// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { useLocation } from 'react-router'
import { mockFetch, renderWithProviders } from '../../test/render'
import { Markdown, PortalMarkdown } from './Markdown'

const SRC = ['# Title', '', '- [ ] first', '- [x] second', '', '```', '- [ ] code, not a task', '```', '', '- [ ] third'].join('\n')

describe('Markdown', () => {
  it('renders GFM and makes task checkboxes clickable with their source index', async () => {
    const user = userEvent.setup()
    const onToggle = vi.fn()
    renderWithProviders(<Markdown text={SRC} onToggleTask={onToggle} />)
    expect(screen.getByRole('heading', { name: 'Title' })).toBeTruthy()
    const boxes = screen.getAllByRole('checkbox') as HTMLInputElement[]
    expect(boxes.map((b) => b.checked)).toEqual([false, true, false])
    await user.click(boxes[1]!)
    expect(onToggle).toHaveBeenLastCalledWith(1, false)
    await user.click(boxes[2]!)
    expect(onToggle).toHaveBeenLastCalledWith(2, true)
  })
  it('keeps checkboxes read-only without a handler', () => {
    renderWithProviders(<Markdown text={SRC} />)
    for (const b of screen.getAllByRole('checkbox') as HTMLInputElement[]) expect(b.disabled).toBe(true)
  })
  it('does not render raw HTML or javascript: links', () => {
    const { container } = renderWithProviders(<Markdown text={'<b>bold</b> [x](javascript:alert(1))'} />)
    expect(container.querySelector('b')).toBeNull()
    expect(container.querySelector('a')?.getAttribute('href') ?? '').not.toContain('javascript:')
  })
  // The safety rests on react-markdown's defaults (no rehype-raw, its urlTransform): pin it with
  // the usual payloads, so a library update or a new plugin cannot quietly open it up.
  const XSS = [
    '<script>alert(1)</script>',
    '<img src=x onerror=alert(1)>',
    '<iframe src="javascript:alert(1)"></iframe>',
    '<a href="javascript:alert(1)" onclick="alert(1)">raw</a>',
    '<svg onload=alert(1)></svg>',
    '[a](javascript:alert(1))',
    '[b](JaVaScRiPt:alert(1))',
    '[c](javascript&#58;alert(1))',
    '[d](vbscript:msgbox(1))',
    '[e](data:text/html,<script>alert(1)</script>)',
    '<javascript:alert(1)>',
    '[f][ref]\n\n[ref]: javascript:alert(1)',
    '![g](javascript:alert(1))',
    '![h](data:image/svg+xml,<svg onload=alert(1)>)',
    '![i](/api/attachments/1" onerror="alert(1))',
  ].join('\n\n')
  const SAFE_URL = /^(https?:\/\/|\/(?!\/)|#|mailto:)/i
  const expectHarmless = (root: HTMLElement) => {
    expect(root.querySelector('script, iframe, svg, object, embed, style')).toBeNull()
    for (const el of root.querySelectorAll('*')) {
      for (const a of el.attributes) {
        expect(a.name, `${el.tagName} ${a.name}`).not.toMatch(/^on/i)
        if (a.name === 'href' || a.name === 'src') {
          if (a.value) expect(a.value, `${el.tagName} ${a.name}`).toMatch(SAFE_URL)
        }
      }
    }
  }
  it('renders no script, event handler or unsafe URL from common XSS payloads', () => {
    const { container } = renderWithProviders(<Markdown text={XSS} />)
    expectHarmless(container)
  })
  it('stays harmless in the customer portal', () => {
    const { container } = renderWithProviders(<PortalMarkdown.Provider value="portal"><Markdown text={XSS} /></PortalMarkdown.Provider>)
    expectHarmless(container)
  })
})

describe('Markdown issue keys', () => {
  const projects = [{ id: 1, key: 'WEB', name: 'Website' }]
  it('links keys of visible projects, not in code or other links, and opens them in place', async () => {
    const user = userEvent.setup()
    const f = mockFetch({ 'GET /api/projects': projects })
    vi.stubGlobal('fetch', f.fn)
    const text = 'Fixed in WEB-12 (not UTF-8 or OPS-1), `WEB-13` and [docs](https://example.com/WEB-14).\n\nSee ' + location.origin + '/i/WEB-15 and ' + location.origin + '/i/WEB-16?full=1'
    const Where = () => { const l = useLocation(); return <output>{l.pathname + l.search}</output> }
    const { container } = renderWithProviders(<><Markdown text={text} /><Where /></>, { route: '/p/WEB/backlog' })
    const ref = await screen.findByRole('link', { name: 'WEB-12' })
    expect(ref.getAttribute('href')).toBe('/i/WEB-12?full=1')
    expect(screen.getByRole('link', { name: 'WEB-15' }).getAttribute('href')).toBe('/i/WEB-15?full=1') // a pasted URL reads as its key
    // copied with the panel's link button (full screen)
    expect(screen.getByRole('link', { name: 'WEB-16' }).getAttribute('href')).toBe('/i/WEB-16?full=1')
    expect(container.querySelectorAll('a.issue-ref')).toHaveLength(3)
    expect(container.querySelector('code')?.textContent).toBe('WEB-13')
    expect(screen.getByRole('link', { name: 'docs' }).getAttribute('target')).toBe('_blank')
    await user.click(ref)
    expect(screen.getByRole('status').textContent).toBe('/p/WEB/backlog?issue=WEB-12') // panel over the backlog
    vi.unstubAllGlobals()
  })

  it('links keys inside nested Markdown, keeps link texts and never nests links', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'GET /api/projects': projects }).fn)
    const text = ['# About WEB-1', '', '*WEB-2* and **WEB-3**', '', '- WEB-4', '', '| a |', '|---|', '| WEB-5 |', '', '[see WEB-6](https://example.com)', '', '[see here](/i/WEB-7) @WEB-8'].join('\n')
    const { container } = renderWithProviders(<Markdown text={text} />)
    await screen.findByRole('link', { name: 'WEB-1' })
    for (const k of ['WEB-2', 'WEB-3', 'WEB-4', 'WEB-5']) expect(screen.getByRole('link', { name: k })).toBeTruthy()
    expect(container.querySelector('a a')).toBeNull()
    expect(screen.getByRole('link', { name: 'see WEB-6' }).getAttribute('href')).toBe('https://example.com')
    const own = screen.getByRole('link', { name: 'see here' })
    expect(own.getAttribute('href')).toBe('/i/WEB-7?full=1')
    expect(own.classList.contains('is-key')).toBe(false)
    expect(screen.queryByRole('link', { name: 'WEB-8' })).toBeNull() // @WEB-8 is a mention
    vi.unstubAllGlobals()
  })
  it('opens issues in a new tab in the editor preview; links to invisible projects stay plain', async () => {
    vi.stubGlobal('fetch', mockFetch({ 'GET /api/projects': projects }).fn)
    renderWithProviders(<Markdown preview text={'WEB-1 and ' + location.origin + '/i/OPS-9'} />)
    const ref = await screen.findByRole('link', { name: 'WEB-1' })
    expect(ref.getAttribute('target')).toBe('_blank')
    const ops = screen.getByRole('link', { name: location.origin + '/i/OPS-9' })
    expect(ops.classList.contains('issue-ref')).toBe(false)
    vi.unstubAllGlobals()
  })
})
