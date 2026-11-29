// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Sprint } from '../../api'
import { mockFetch, renderWithProviders } from '../../test/render'
import { SprintModal } from './SprintModals'

afterEach(() => vi.unstubAllGlobals())

const SPRINT: Sprint = {
  id: 5, project_id: 1, name: 'Sprint 1', goal: '', state: 'planned',
  start_date: '2030-02-10', end_date: '2030-02-01', created_at: '2026-01-01T00:00:00Z', closed_at: null,
}

describe('starting a sprint', () => {
  it('explains an end date before the start date in plain words', async () => {
    const f = mockFetch({
      'PATCH /api/sprints/5': SPRINT,
      'POST /api/sprints/5/start': () => new Response(JSON.stringify({ error: 'invalid_dates', message: 'end date is before start date' }), { status: 400 }),
    })
    vi.stubGlobal('fetch', f.fn)
    renderWithProviders(<SprintModal sprint={SPRINT} mode="start" projectKey="WEB" onClose={() => {}} />)
    await userEvent.setup().click(screen.getByRole('button', { name: 'Start sprint' }))
    expect(await screen.findByText('The end date is before the start date.')).toBeTruthy()
    expect(screen.queryByText(/end date is before start date/)).toBeNull()
  })
})
