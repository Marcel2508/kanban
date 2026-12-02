// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mockFetch, renderWithProviders } from '../../test/render'
import { TitleEditor } from './TitleEditor'

beforeEach(() => vi.stubGlobal('fetch', mockFetch({ 'GET /api/projects': [{ id: 1, key: 'WEB', name: 'Website' }] }).fn))
afterEach(() => vi.unstubAllGlobals())

describe('TitleEditor', () => {
  it('links issue keys; clicking beside a key edits the title', async () => {
    const user = userEvent.setup()
    const onSave = vi.fn()
    renderWithProviders(<TitleEditor value="Follow-up of WEB-3" canEdit onSave={onSave} />)
    const ref = await screen.findByRole('link', { name: 'WEB-3' })
    await user.click(ref)
    expect(screen.queryByRole('textbox')).toBeNull() // the key opened the issue, no editing
    await user.click(screen.getByRole('heading'))
    const box = screen.getByRole('textbox') as HTMLTextAreaElement
    expect(document.activeElement).toBe(box)
    await user.type(box, ' and WEB-4{Enter}')
    expect(onSave).toHaveBeenCalledWith('Follow-up of WEB-3 and WEB-4')
  })
  it('Escape reverts without saving and shows the linked title again', async () => {
    const user = userEvent.setup()
    const onSave = vi.fn()
    renderWithProviders(<TitleEditor value="See WEB-3" canEdit onSave={onSave} />)
    await screen.findByRole('link', { name: 'WEB-3' })
    await user.click(screen.getByRole('heading'))
    await user.type(screen.getByRole('textbox'), ' x{Escape}')
    expect(onSave).not.toHaveBeenCalled()
    expect(await screen.findByRole('link', { name: 'WEB-3' })).toBeTruthy()
  })
  it('enters editing with Enter on the focused heading, not on focus alone', async () => {
    const user = userEvent.setup()
    renderWithProviders(<TitleEditor value="See WEB-3" canEdit onSave={() => {}} />)
    await screen.findByRole('link', { name: 'WEB-3' })
    screen.getByRole('heading').focus()
    expect(screen.queryByRole('textbox')).toBeNull()
    await user.keyboard('{Enter}')
    expect(screen.getByRole('textbox')).toBeTruthy()
    await user.tab() // blur without a change: back to the linked heading
    expect(await screen.findByRole('link', { name: 'WEB-3' })).toBeTruthy()
  })
  it('stays a plain text field without keys; read-only titles still link', async () => {
    const f = renderWithProviders(<TitleEditor value="Plain title UTF-8" canEdit onSave={() => {}} />)
    await waitFor(() => expect(f.container.ownerDocument.querySelector('textarea')).toBeTruthy())
    expect((screen.getByRole('textbox') as HTMLTextAreaElement).value).toBe('Plain title UTF-8')
    f.unmount()
    renderWithProviders(<TitleEditor value="See WEB-3" canEdit={false} onSave={() => {}} />)
    expect(await screen.findByRole('link', { name: 'WEB-3' })).toBeTruthy()
    expect(screen.queryByRole('textbox')).toBeNull()
  })
})
