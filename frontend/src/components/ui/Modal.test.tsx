// @vitest-environment jsdom
import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithProviders } from '../../test/render'
import { Modal } from './Modal'

describe('Modal', () => {
  it('renders into document.body, outside a parent section (so margins cannot shrink the backdrop)', () => {
    const { container } = renderWithProviders(
      <section className="settings-section"><Modal title="New project" onClose={() => {}}>body</Modal></section>,
    )
    const dialog = screen.getByRole('dialog')
    expect(container.querySelector('.modal-backdrop')).toBeNull()
    expect(dialog.closest('.modal-backdrop')?.parentElement).toBe(document.body)
    expect(dialog.textContent).toContain('body')
  })

  it('closes on a tap/press on the backdrop, not inside the dialog', () => {
    const onClose = vi.fn()
    renderWithProviders(<Modal title="T" onClose={onClose}><input aria-label="field" /></Modal>)
    fireEvent.pointerDown(screen.getByLabelText('field'))
    expect(onClose).not.toHaveBeenCalled()
    fireEvent.pointerDown(screen.getByRole('dialog').parentElement!)
    expect(onClose).toHaveBeenCalledTimes(1)
  })
})
