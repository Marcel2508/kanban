// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Version } from '../../api'
import { issue, project, projectData } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import { VersionsTab } from './VersionsTab'

afterEach(() => vi.unstubAllGlobals())

const V1: Version = { id: 1, project_id: 1, name: '1.0', description: '', release_date: null, released: true, created_at: '2026-01-01T00:00:00Z' }

describe('versions settings: issue counts', () => {
  it('count the issues of closed sprints too', async () => {
    // A released version's issues usually sit in closed sprints, which the board's list leaves out.
    const f = mockFetch({
      'GET /api/projects/WEB/issues?include_closed=1': [
        issue({ id: 1, key: 'WEB-1', version_id: 1, sprint_id: 7 }),
        issue({ id: 2, key: 'WEB-2', version_id: 1, sprint_id: 7 }),
        issue({ id: 3, key: 'WEB-3', version_id: null }),
      ],
    })
    vi.stubGlobal('fetch', f.fn)
    renderWithProviders(<VersionsTab data={projectData({ project: project({ role: 'owner' }), versions: [V1] })} />)
    expect(await screen.findByText('2 issues')).toBeTruthy()
  })

  it('shows no count while the issues are loading', () => {
    vi.stubGlobal('fetch', () => new Promise(() => {}))
    renderWithProviders(<VersionsTab data={projectData({ project: project({ role: 'owner' }), versions: [V1] })} />)
    expect(screen.getAllByRole('textbox', { name: 'Version name' }).length).toBeGreaterThan(0)
    expect(screen.queryByText('0 issues')).toBeNull()
  })
})
