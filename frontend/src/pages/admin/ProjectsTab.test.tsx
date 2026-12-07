// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { project } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import { ProjectsTab } from './ProjectsTab'

let f: ReturnType<typeof mockFetch>
beforeEach(() => {
  f = mockFetch({
    'GET /api/projects': [project(), project({ id: 2, key: 'SUP', name: 'Support', use_sprints: false, is_support: true })],
    'POST /api/projects': (init?: RequestInit) => project({ id: 3, ...JSON.parse(String(init?.body)) }),
  })
  vi.stubGlobal('fetch', f.fn)
})
afterEach(() => vi.unstubAllGlobals())

describe('admin projects', () => {
  it('marks support boards in the list', async () => {
    renderWithProviders(<ProjectsTab />)
    const row = (await screen.findByText('Support')).closest('tr')!
    expect(row.querySelector('.cell-sprints')?.textContent).toBe('Support board')
  })

  it('creates a support board: switching it on turns sprints off, as in the settings', async () => {
    const u = userEvent.setup()
    renderWithProviders(<ProjectsTab />)
    await u.click(await screen.findByRole('button', { name: 'New project' }))
    await u.type(screen.getByLabelText('Project name'), 'Help desk')
    const sprints = screen.getByRole('checkbox', { name: /^Use sprints/ })
    await u.click(sprints)
    expect((sprints as HTMLInputElement).checked).toBe(true)
    await u.click(screen.getByRole('checkbox', { name: /^Support board/ }))
    expect((sprints as HTMLInputElement).checked).toBe(false)
    expect((sprints as HTMLInputElement).disabled).toBe(true)
    await u.click(screen.getByRole('button', { name: 'Create' }))
    await waitFor(() => expect(f.calls.some((c) => c.method === 'POST')).toBe(true))
    const body = JSON.parse(String(f.calls.find((c) => c.method === 'POST')!.init?.body))
    expect(body).toMatchObject({ name: 'Help desk', is_support: true, use_sprints: false })
  })
})
