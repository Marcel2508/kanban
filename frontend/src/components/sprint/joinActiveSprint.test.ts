import { describe, expect, it } from 'vitest'
import type { Sprint } from '../../api'
import { joinsActiveSprint } from './joinActiveSprint'

const sprints = [
  { id: 1, state: 'active', name: 'S1' },
  { id: 2, state: 'planned', name: 'S2' },
] as Sprint[]

describe('joinsActiveSprint', () => {
  it('returns the running sprint when an issue moves into it', () => {
    expect(joinsActiveSprint(sprints, null, 1)?.name).toBe('S1')
    expect(joinsActiveSprint(sprints, 2, 1)?.name).toBe('S1')
  })
  it('is null for no change, planned sprints or the backlog', () => {
    expect(joinsActiveSprint(sprints, 1, 1)).toBeNull()
    expect(joinsActiveSprint(sprints, null, 2)).toBeNull()
    expect(joinsActiveSprint(sprints, 1, null)).toBeNull()
  })
})
