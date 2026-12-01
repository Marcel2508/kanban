import { describe, expect, it } from 'vitest'
import { issueHere } from './issueLink'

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
  })
})
