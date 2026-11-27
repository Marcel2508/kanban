import { describe, expect, it } from 'vitest'
import { qk } from './queryKeys'

/** True when invalidating `prefix` also invalidates `key` (React Query prefix matching). */
const covers = (prefix: readonly unknown[], key: readonly unknown[]) => prefix.every((p, i) => Object.is(p, key[i]))

describe('query keys', () => {
  it('nests issue links below the project issue list (live updates refresh them)', () => {
    expect(covers(qk.issues('WEB'), qk.links('WEB'))).toBe(true)
    expect(covers(qk.allIssueLists, qk.issues('WEB'))).toBe(true)
  })
  it('nests GitLab refs below the issue detail', () => {
    expect(covers(qk.issue('WEB-1'), qk.issueRefs('WEB-1'))).toBe(true)
    expect(covers(qk.allIssues, qk.issue('WEB-1'))).toBe(true)
  })
  it('groups project data and notification keys', () => {
    expect(covers(qk.allProjects, qk.project('WEB'))).toBe(true)
    expect(covers(qk.notifications, qk.unreadCount)).toBe(true)
    expect(covers(qk.notifications, qk.notificationList(20, true))).toBe(true)
  })
  it('keeps unrelated resources apart', () => {
    expect(covers(qk.issues('WEB'), qk.issues('APP'))).toBe(false)
    expect(covers(qk.issue('WEB-1'), qk.issue('WEB-10'))).toBe(false)
    expect(covers(qk.projects, qk.project('WEB'))).toBe(false)
    expect(covers(qk.allIssues, qk.issues('WEB'))).toBe(false)
  })
})
