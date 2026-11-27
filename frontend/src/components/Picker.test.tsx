// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithProviders } from '../test/render'
import { Select, type PickerOption } from './Picker'

const OPTIONS: PickerOption[] = [
  { value: 'low', label: 'Low' },
  { value: 'medium', label: 'Medium' },
  { value: 'high', label: 'High', keywords: 'urgent' },
]

function Harness({ onChange, searchable }: { onChange?: (v: string) => void; searchable?: boolean }) {
  const [v, setV] = useState('medium')
  return <Select ariaLabel="Priority" value={v} options={OPTIONS} searchable={searchable} onChange={(x) => { setV(x); onChange?.(x) }} />
}

const trigger = () => screen.getByRole('button', { name: 'Priority' })

describe('Picker / Select', () => {
  it('opens with ArrowDown on the current value and picks with arrows + Enter', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    renderWithProviders(<Harness onChange={onChange} />)
    expect(trigger().textContent).toContain('Medium')

    trigger().focus()
    await user.keyboard('{ArrowDown}')
    const list = screen.getByRole('listbox', { name: 'Priority' })
    expect(trigger().getAttribute('aria-expanded')).toBe('true')
    expect(document.activeElement).toBe(list)
    expect(screen.getByRole('option', { name: 'Medium' }).classList.contains('sel')).toBe(true)

    await user.keyboard('{ArrowDown}{Enter}')
    expect(onChange).toHaveBeenCalledWith('high')
    expect(screen.queryByRole('listbox')).toBeNull()
    expect(trigger().textContent).toContain('High')
    // focus returns to the trigger
    expect(document.activeElement).toBe(trigger())
  })
  it('clamps arrow navigation at both ends', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    renderWithProviders(<Harness onChange={onChange} />)
    await user.click(trigger())
    await user.keyboard('{ArrowUp}{ArrowUp}{ArrowUp}{Enter}')
    expect(onChange).toHaveBeenLastCalledWith('low')
  })
  it('Escape closes without changing and does not reach global handlers', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    const outer = vi.fn()
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') outer() }
    window.addEventListener('keydown', onKey)
    renderWithProviders(<Harness onChange={onChange} />)
    await user.click(trigger())
    await user.keyboard('{ArrowDown}{Escape}')
    expect(screen.queryByRole('listbox')).toBeNull()
    expect(onChange).not.toHaveBeenCalled()
    expect(outer).not.toHaveBeenCalled()
    window.removeEventListener('keydown', onKey)
  })
  it('selecting the current value does not fire onChange', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    renderWithProviders(<Harness onChange={onChange} />)
    await user.click(trigger())
    await user.click(screen.getByRole('option', { name: 'Medium' }))
    expect(onChange).not.toHaveBeenCalled()
  })
  it('type-to-search filters by label and keywords', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    renderWithProviders(<Harness onChange={onChange} searchable />)
    await user.click(trigger())
    await user.keyboard('urg')
    expect(screen.getAllByRole('option').map((o) => o.textContent)).toEqual(['High'])
    await user.keyboard('{Enter}')
    expect(onChange).toHaveBeenCalledWith('high')

    await user.click(trigger())
    await user.keyboard('zzz')
    expect(screen.queryAllByRole('option')).toHaveLength(0)
    expect(screen.getByText('No results')).toBeTruthy()
  })
})
