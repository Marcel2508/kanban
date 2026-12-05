import { describe, expect, it } from 'vitest'
import { issueHere, withIssue } from './issueLink'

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
