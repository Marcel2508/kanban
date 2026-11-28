// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { qk } from '../../api'
import { issueDetail, projectData } from '../../test/fixtures'
import { mockFetch, renderWithProviders, testQueryClient } from '../../test/render'
import IssuePanel from './IssuePanel'

beforeEach(() => vi.stubGlobal('fetch', mockFetch({}).fn)) // links/refs: 404 is fine here
afterEach(() => vi.unstubAllGlobals())

describe('IssuePanel layout', () => {
  it('keeps the properties before the description, inside the side-rail wrappers', async () => {
    const client = testQueryClient()
    const issue = issueDetail({ key: 'WEB-1', title: 'Hero section', description: 'Some **text**' })
    client.setQueryData(qk.issue('WEB-1'), issue)
    client.setQueryData(qk.project('WEB'), projectData())
    const { container } = renderWithProviders(<IssuePanel issueKey="WEB-1" onClose={() => {}} />, { client })
    expect(await screen.findByText('Hero section')).toBeTruthy()

    const body = container.querySelector('.panel-scroll > .panel-body')
    const side = body?.querySelector(':scope > .panel-side')
    const main = body?.querySelector(':scope > .panel-main')
    expect(side?.querySelector('.props')).toBeTruthy()
    expect(main?.textContent).toContain('text')
    // narrow panels (and phones) show the same order as before: properties, then description
    expect(side!.compareDocumentPosition(main!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })
})
