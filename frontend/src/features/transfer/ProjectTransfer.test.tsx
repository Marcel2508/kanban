// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useLocation } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { mockFetch, renderWithProviders } from '../../test/render'
import type { ImportReport } from './api'
import { ExportSection, ImportProjectModal, keyChangesText } from './ProjectTransfer'

afterEach(() => vi.unstubAllGlobals())

const report = (dry: boolean, created = true): ImportReport => ({
  dry_run: dry, project_key: 'WEB2', project_created: created, file_project: { key: 'WEB', name: 'Website' },
  counts: { issues: { created: 12, updated: 0, skipped: 0 }, comments: { created: 3, updated: 0, skipped: 0 }, links: { created: 0, updated: 0, skipped: 0 } },
  users: [{ name: 'Ben Harris', result: 'created' }, { name: 'Anna', result: 'matched', local: 'anna' }],
  key_changes: [], warnings: ['link 7 → 9 references an unknown issue'],
})
const Where = () => { const l = useLocation(); return <output>{l.pathname}</output> }
const file = () => new File(['PK\x03\x04'], 'WEB-2026-12-02.kanban.zip', { type: 'application/zip' })
const field = (init: RequestInit | undefined, name: string) => (init?.body as FormData).get(name)
const projects = [{ id: 1, key: 'WEB', name: 'Website' }, { id: 2, key: 'OPS', name: 'Operations' }]
const errorResponse = (code: string, message: string) => new Response(JSON.stringify({ error: code, message }), { status: 409 })

describe('project transfer', () => {
  it('offers the export as a download link', () => {
    renderWithProviders(<ExportSection projectKey="WEB" />)
    const a = screen.getByRole('link', { name: 'Download as file' })
    expect(a.getAttribute('href')).toBe('/api/projects/WEB/export')
    expect(a.hasAttribute('download')).toBe(true)
  })

  it('checks first, shows the report, then imports and opens the project', async () => {
    const user = userEvent.setup()
    const onClose = vi.fn()
    const f = mockFetch({
      'GET /api/projects': projects,
      'POST /api/admin/import': (init: RequestInit | undefined) => report(field(init, 'dry_run') === '1'),
    })
    vi.stubGlobal('fetch', f.fn)
    renderWithProviders(<><ImportProjectModal onClose={onClose} /><Where /></>, { route: '/admin' })
    expect((screen.getByRole('button', { name: 'Check' }) as HTMLButtonElement).disabled).toBe(true) // no file yet
    await user.upload(screen.getByTestId('import-file'), file())
    expect(screen.getByText('WEB-2026-12-02.kanban.zip')).toBeTruthy()
    await user.type(screen.getByRole('textbox', { name: 'Key' }), 'web2{Enter}') // Enter checks

    const rep = await screen.findByText(/Creates the new project WEB2/)
    expect(rep.closest('.transfer-report')?.textContent).toContain('Issues')
    expect(screen.getByText(/New users, deactivated/).textContent).toContain('Ben Harris')
    expect(screen.getByText(/Existing accounts/).textContent).toContain('Anna (anna)')
    expect(screen.queryByText('Links')).toBeNull() // nothing happened to links: no row
    const dry = f.calls.find((c) => c.method === 'POST')!
    expect(field(dry.init, 'dry_run')).toBe('1')
    expect(field(dry.init, 'key')).toBe('WEB2')

    await user.click(screen.getByRole('button', { name: 'Import' }))
    await waitFor(() => expect(document.querySelector('output')?.textContent).toBe('/p/WEB2/board'))
    expect(onClose).toHaveBeenCalled()
    const real = f.calls.filter((c) => c.method === 'POST')[1]!
    expect(field(real.init, 'dry_run')).toBeNull()
  })

  it('drops a report when the target changes; updating needs a project and sends `into`', async () => {
    const user = userEvent.setup()
    const f = mockFetch({
      'GET /api/projects': projects,
      'POST /api/admin/import': (init: RequestInit | undefined) => report(true, !field(init, 'into')),
    })
    vi.stubGlobal('fetch', f.fn)
    renderWithProviders(<ImportProjectModal onClose={() => {}} />)
    await user.upload(screen.getByTestId('import-file'), file())
    await user.click(screen.getByRole('button', { name: 'Check' }))
    await screen.findByText(/Creates the new project/)
    await user.type(screen.getByRole('textbox', { name: 'Key' }), 'X')
    expect(screen.queryByText(/Creates the new project/)).toBeNull()
    expect(screen.getByRole('button', { name: 'Check' })).toBeTruthy() // a new check first

    await user.click(screen.getByRole('radio', { name: /Update an existing project/ }))
    expect((screen.getByRole('button', { name: 'Check' }) as HTMLButtonElement).disabled).toBe(true)
    await user.click(screen.getByRole('button', { name: 'Choose project …' }))
    await user.click(await screen.findByRole('option', { name: 'Operations (OPS)' }))
    await user.click(screen.getByRole('button', { name: 'Check' }))
    expect(await screen.findByText(/Updates the project WEB2/)).toBeTruthy()
    const last = f.calls.filter((c) => c.method === 'POST').at(-1)!
    expect(field(last.init, 'into')).toBe('OPS')
    expect(field(last.init, 'key')).toBeNull()
  })

  it('shows why a check failed, and checks again after a change', async () => {
    const user = userEvent.setup()
    let n = 0
    vi.stubGlobal('fetch', mockFetch({
      'GET /api/projects': projects,
      'POST /api/admin/import': () => (n++ === 0 ? errorResponse('project_exists', 'project already exists: WEB') : report(true)),
    }).fn)
    renderWithProviders(<ImportProjectModal onClose={() => {}} />)
    await user.upload(screen.getByTestId('import-file'), file())
    await user.click(screen.getByRole('button', { name: 'Check' }))
    expect((await screen.findByRole('alert')).textContent).toContain('This project key exists here already')
    await user.type(screen.getByRole('textbox', { name: 'Key' }), 'NEU')
    expect(screen.queryByRole('alert')).toBeNull()
    await user.click(screen.getByRole('button', { name: 'Check' }))
    expect(await screen.findByText(/Creates the new project/)).toBeTruthy()
  })

  it('summarizes changed keys', () => {
    const same = Array.from({ length: 14 }, (_, i) => ({ old: `WEB-${i + 1}`, new: `COPY-${i + 1}` }))
    expect(keyChangesText(same)).toBe('WEB-… → COPY-… (14)')
    expect(keyChangesText([{ old: 'WEB-1', new: 'WEB-15' }, { old: 'WEB-2', new: 'WEB-16' }])).toBe('WEB-1 → WEB-15, WEB-2 → WEB-16')
    const many = Array.from({ length: 12 }, (_, i) => ({ old: `WEB-${i + 1}`, new: `WEB-${i + 20}` }))
    expect(keyChangesText(many)).toMatch(/, … \(\+2\)$/)
  })
})
