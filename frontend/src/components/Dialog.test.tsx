// @vitest-environment jsdom
import { act, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { renderWithProviders } from '../test/render'
import { confirmDialog, DialogHost } from './Dialog'

function ask(opts: Parameters<typeof confirmDialog>[0]) {
  let result: Promise<boolean> = Promise.resolve(false)
  act(() => { result = confirmDialog(opts) })
  return result
}

describe('confirmDialog', () => {
  it('resolves true on confirm and focuses the confirm button', async () => {
    const user = userEvent.setup()
    renderWithProviders(<DialogHost />)
    const result = ask({ title: 'Delete lane?', message: 'Really?', confirmLabel: 'Delete', danger: true })
    const dialog = screen.getByRole('alertdialog', { name: 'Delete lane?' })
    expect(dialog.textContent).toContain('Really?')
    const ok = screen.getByRole('button', { name: 'Delete' })
    expect(document.activeElement).toBe(ok)
    expect(ok.className).toContain('btn-danger')
    await user.click(ok)
    await expect(result).resolves.toBe(true)
    expect(screen.queryByRole('alertdialog')).toBeNull()
  })
  it('resolves false on cancel and on Escape', async () => {
    const user = userEvent.setup()
    renderWithProviders(<DialogHost />)
    const first = ask({ title: 'One?' })
    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    await expect(first).resolves.toBe(false)

    const second = ask({ title: 'Two?' })
    await user.keyboard('{Escape}')
    await expect(second).resolves.toBe(false)
  })
  it('requires typing the expected text (case-insensitive) before confirming', async () => {
    const user = userEvent.setup()
    renderWithProviders(<DialogHost />)
    const result = ask({ title: 'Delete project WEB?', confirmLabel: 'Delete project', expect: 'WEB' })
    const ok = screen.getByRole('button', { name: 'Delete project' }) as HTMLButtonElement
    const input = screen.getByRole('textbox', { name: 'Type “WEB” to confirm' })
    expect(document.activeElement).toBe(input)
    expect(ok.disabled).toBe(true)
    await user.keyboard('we{Enter}')
    expect(screen.queryByRole('alertdialog')).not.toBeNull()
    await user.keyboard('b')
    expect(ok.disabled).toBe(false)
    await user.keyboard('{Enter}')
    await expect(result).resolves.toBe(true)
  })
})
