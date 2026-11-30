// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { issue, issueDetail, projectData, sprint } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import IssueLinks from './IssueLinks'

const epic = issue({ id: 1, title: 'Epic' })
const open = issue({ id: 2, title: 'Open child' })
// finished child in a closed sprint: not part of the default issue list
const finished = issue({ id: 3, title: 'Finished child', lane_id: 3, sprint_id: 9 })
const link = (id: number, target: number) => ({ id, type: 'relates', source_id: target, target_id: 1, source_key: `WEB-${target}`, target_key: 'WEB-1', created_at: '' })

beforeEach(() => {
  vi.stubGlobal('fetch', mockFetch({
    'GET /api/projects/WEB/links': [link(1, 2), link(2, 3)],
    'GET /api/projects/WEB/issues': [epic, open],
    'GET /api/projects/WEB/issues?include_closed=1': [epic, open, finished],
  }).fn)
})
afterEach(() => vi.unstubAllGlobals())

describe('IssueLinks', () => {
  it('shows title and status of linked issues from closed sprints', async () => {
    const data = projectData({ sprints: [sprint({ id: 9, state: 'closed' })] })
    renderWithProviders(<IssueLinks issue={issueDetail({ id: 1 })} data={data} canEdit={false} />)
    expect(await screen.findByText('Finished child')).toBeTruthy()
    expect(screen.getByText('Open child')).toBeTruthy()
    const row = screen.getByText('Finished child').closest('.link-row')
    expect(row?.textContent).toContain('Done')
  })
})
