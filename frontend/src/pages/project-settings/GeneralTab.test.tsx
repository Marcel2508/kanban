// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { project, projectData } from '../../test/fixtures'
import { mockFetch, renderWithProviders } from '../../test/render'
import { GeneralTab } from './GeneralTab'

afterEach(() => vi.unstubAllGlobals())

const MAIN = 'https://kanban.example.com'
const SUPPORT = 'https://support.example.org'
const bodyOf = (f: ReturnType<typeof mockFetch>) => JSON.parse(String(f.calls.find((c) => c.method === 'PATCH')!.init!.body))

describe('project settings: address for links', () => {
  it('is offered only when the admin listed further addresses', () => {
    renderWithProviders(<GeneralTab canManage data={projectData({ public_urls: [MAIN] })} />)
    expect(screen.queryByRole('button', { name: 'Address for links' })).toBeNull()
  })

  it('chooses one of the addresses and sends it', async () => {
    const user = userEvent.setup()
    const f = mockFetch({ 'PATCH /api/projects/WEB': project({ base_url: SUPPORT }) })
    vi.stubGlobal('fetch', f.fn)
    renderWithProviders(<GeneralTab canManage data={projectData({ public_urls: [MAIN, SUPPORT] })} />)
    const field = screen.getByRole('button', { name: 'Address for links' })
    expect(field.textContent).toContain(MAIN)
    await user.click(field)
    expect(screen.getByRole('option', { name: /Main address/ }).textContent).toContain(MAIN)
    await user.click(screen.getByRole('option', { name: SUPPORT }))
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(f.calls.some((c) => c.method === 'PATCH')).toBe(true))
    expect(bodyOf(f).base_url).toBe(SUPPORT)
  })

  it('leaves a removed address alone unless it is changed', async () => {
    const user = userEvent.setup()
    const f = mockFetch({ 'PATCH /api/projects/WEB': project() })
    vi.stubGlobal('fetch', f.fn)
    const data = projectData({ project: project({ base_url: 'https://gone.example.org' }), public_urls: [MAIN, SUPPORT] })
    renderWithProviders(<GeneralTab canManage data={data} />)
    expect(screen.getByRole('button', { name: 'Address for links' }).textContent).toContain(MAIN) // falls back
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(f.calls.some((c) => c.method === 'PATCH')).toBe(true))
    expect('base_url' in bodyOf(f)).toBe(false)
  })

  it('switches back to the main address', async () => {
    const user = userEvent.setup()
    const f = mockFetch({ 'PATCH /api/projects/WEB': project() })
    vi.stubGlobal('fetch', f.fn)
    renderWithProviders(<GeneralTab canManage data={projectData({ project: project({ base_url: SUPPORT }), public_urls: [MAIN, SUPPORT] })} />)
    await user.click(screen.getByRole('button', { name: 'Address for links' }))
    await user.click(screen.getByRole('option', { name: /Main address/ }))
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(f.calls.some((c) => c.method === 'PATCH')).toBe(true))
    expect(bodyOf(f).base_url).toBe('')
  })

  it('is not shown to people who cannot manage the project', () => {
    renderWithProviders(<GeneralTab canManage={false} data={projectData({ public_urls: [MAIN, SUPPORT] })} />)
    expect(screen.queryByRole('button', { name: 'Address for links' })).toBeNull()
  })
})
