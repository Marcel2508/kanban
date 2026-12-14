import { afterEach, describe, expect, it, vi } from 'vitest'
import { issueBoardUrl, issueClickProps, issueHere, newTabUrl, wantsNewTab, withIssue, withoutPanel } from './issueLink'

describe('issueHere', () => {
  it('opens the issue on the current page of its project, keeping other parameters', () => {
    expect(issueHere('/p/WEB/backlog', '', 'WEB-12')).toBe('/p/WEB/backlog?issue=WEB-12')
    expect(issueHere('/p/web/roadmap', '?view=x&issue=WEB-1', 'WEB-12')).toBe('/p/web/roadmap?view=x&issue=WEB-12')
    expect(issueHere('/p/WEB', '', 'WEB-3')).toBe('/p/WEB?issue=WEB-3')
  })
  it('leaves other projects and pages outside projects to /i/KEY', () => {
    expect(issueHere('/p/OPS/backlog', '', 'WEB-12')).toBeNull()
    expect(issueHere('/p/WEBSHOP/backlog', '', 'WEB-12')).toBeNull()
    expect(issueHere('/admin', '', 'WEB-12')).toBeNull()
    expect(issueHere('/p/WEB/board', '', 'nokey')).toBeNull()
    expect(issueHere('/p/NOKE/board', '', 'nokey')).toBeNull() // no dash: not a key
    expect(issueHere('/p/WEB/board', '', '-1')).toBeNull()
  })
  it('decodes the project segment and survives a malformed one', () => {
    expect(issueHere('/p/%57EB/board', '', 'WEB-1')).toBe('/p/%57EB/board?issue=WEB-1')
    expect(issueHere('/p/%E0%A4%A/board', '', 'WEB-1')).toBeNull()
  })
})

describe('withIssue', () => {
  it('opens an issue in the panel, keeping the page\'s other parameters', () => {
    expect(withIssue('?without=10&issue=WEB-1', 'WEB-2')).toBe('?without=10&issue=WEB-2')
    expect(withIssue('', 'WEB-2')).toBe('?issue=WEB-2')
  })
})

describe('new tab', () => {
  afterEach(() => vi.unstubAllGlobals())
  const click = (over: Partial<{ metaKey: boolean; ctrlKey: boolean; button: number }> = {}) => ({ metaKey: false, ctrlKey: false, button: 0, preventDefault: vi.fn(), ...over })

  it('is asked for with ⌘/Ctrl or the middle button and shows the issue full screen', () => {
    expect(newTabUrl('WEB-12')).toBe('/i/WEB-12?full=1')
    expect(wantsNewTab(click())).toBe(false)
    expect(wantsNewTab(click({ metaKey: true }))).toBe(true)
    expect(wantsNewTab(click({ ctrlKey: true }))).toBe(true)
    expect(wantsNewTab(click({ button: 1 }))).toBe(true)
  })

  it('opens the issue in place on a plain click, else in a new tab', () => {
    const win = vi.fn()
    vi.stubGlobal('window', { open: win })
    const open = vi.fn()
    const p = issueClickProps('WEB-3', open)
    p.onClick(click())
    expect(open).toHaveBeenCalledTimes(1)
    expect(win).not.toHaveBeenCalled()
    p.onClick(click({ metaKey: true }))
    p.onAuxClick(click({ button: 1 }))
    p.onAuxClick(click({ button: 2 })) // right button: the context menu
    expect(open).toHaveBeenCalledTimes(1)
    expect(win).toHaveBeenCalledTimes(2)
    expect(win).toHaveBeenCalledWith('/i/WEB-3?full=1', '_blank', 'noopener')
    const down = click({ button: 1 })
    p.onMouseDown(down)
    expect(down.preventDefault).toHaveBeenCalled()
  })
})

describe('panel URLs', () => {
  it('closing the panel drops the issue and its full screen flag, nothing else', () => {
    expect(withoutPanel('?issue=WEB-1&full=1')).toBe('')
    expect(withoutPanel('?view=x&issue=WEB-1&full=1&q=a')).toBe('?view=x&q=a')
    expect(withoutPanel('')).toBe('')
  })
  it('/i/KEY opens the issue over its board, full screen only when asked for', () => {
    expect(issueBoardUrl('WEB', 'WEB-1', '')).toBe('/p/WEB/board?issue=WEB-1')
    expect(issueBoardUrl('WEB', 'WEB-1', '?full=1')).toBe('/p/WEB/board?issue=WEB-1&full=1')
    expect(issueBoardUrl('WEB', 'WEB-1', '?full=0')).toBe('/p/WEB/board?issue=WEB-1')
  })
})
