// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import { Route, Routes, useLocation } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { issueDetail } from '../test/fixtures'
import { mockFetch, renderWithProviders } from '../test/render'
import IssueRedirect from './IssueRedirect'

afterEach(() => vi.unstubAllGlobals())

function Where() {
  const l = useLocation()
  return <output>{l.pathname + l.search}</output>
}

function show(route: string) {
  vi.stubGlobal('fetch', mockFetch({ 'GET /api/issues/WEB-1': issueDetail({ key: 'WEB-1', project_key: 'WEB' }) }).fn)
  renderWithProviders(
    <Routes>
      <Route path="i/:issueKey" element={<IssueRedirect />} />
      <Route path="browse/:issueKey" element={<IssueRedirect full />} />
      <Route path="*" element={<Where />} />
    </Routes>,
    { route },
  )
}

describe('IssueRedirect', () => {
  it.each([
    ['/i/WEB-1', '/p/WEB/board?issue=WEB-1'],
    ['/i/WEB-1?full=1', '/p/WEB/board?issue=WEB-1&full=1'],
    // the Jira-style address always opens full screen
    ['/browse/WEB-1', '/p/WEB/board?issue=WEB-1&full=1'],
  ])('%s → %s', async (route, want) => {
    show(route)
    expect((await screen.findByRole('status')).textContent).toBe(want)
  })

  it("uses the issue's own key (a lowercase address still lands on WEB-1)", async () => {
    vi.stubGlobal('fetch', mockFetch({ 'GET /api/issues/web-1': issueDetail({ key: 'WEB-1', project_key: 'WEB' }) }).fn)
    renderWithProviders(
      <Routes>
        <Route path="browse/:issueKey" element={<IssueRedirect full />} />
        <Route path="*" element={<Where />} />
      </Routes>,
      { route: '/browse/web-1' },
    )
    expect((await screen.findByRole('status')).textContent).toBe('/p/WEB/board?issue=WEB-1&full=1')
  })

  it('says so when the issue does not exist', async () => {
    show('/browse/WEB-99')
    expect(await screen.findByText('Not found')).toBeTruthy()
  })
})
