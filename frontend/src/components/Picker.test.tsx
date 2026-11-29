// @vitest-environment jsdom
import { act, fireEvent, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithProviders } from '../test/render'
import { Picker, Select, type PickerOption } from './Picker'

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

  it('stays open when an unrelated element scrolls, follows page scrolls', async () => {
    const user = userEvent.setup()
    renderWithProviders(<><input aria-label="Other" /><Harness /></>)
    await user.click(trigger())
    // e.g. a text field resetting its scrollLeft on blur (closed the menu instantly on phones)
    fireEvent.scroll(screen.getByRole('textbox', { name: 'Other' }))
    expect(screen.getByRole('listbox')).toBeTruthy()
    // the page itself scrolling (iOS pans for the keyboard): the menu follows the trigger
    fireEvent.scroll(document)
    expect(screen.getByRole('listbox')).toBeTruthy()
  })
  it('closes on a width change but not on a height-only resize (on-screen keyboard)', async () => {
    const user = userEvent.setup()
    renderWithProviders(<Harness />)
    await user.click(trigger())
    const { innerWidth, innerHeight } = window
    try {
      act(() => { Object.defineProperty(window, 'innerHeight', { value: innerHeight - 300, configurable: true }); window.dispatchEvent(new Event('resize')) })
      expect(screen.getByRole('listbox')).toBeTruthy()
      act(() => { Object.defineProperty(window, 'innerWidth', { value: innerWidth - 100, configurable: true }); window.dispatchEvent(new Event('resize')) })
      expect(screen.queryByRole('listbox')).toBeNull()
    } finally {
      Object.defineProperty(window, 'innerWidth', { value: innerWidth, configurable: true })
      Object.defineProperty(window, 'innerHeight', { value: innerHeight, configurable: true })
    }
  })
  it('closes on a pointer press outside', async () => {
    const user = userEvent.setup()
    renderWithProviders(<><p>outside</p><Harness /></>)
    await user.click(trigger())
    await user.pointer({ keys: '[MouseLeft]', target: screen.getByText('outside') })
    expect(screen.queryByRole('listbox')).toBeNull()
  })
  it('does not focus the search box on touch devices (no keyboard popping up)', async () => {
    const user = userEvent.setup()
    vi.stubGlobal('matchMedia', (q: string) => ({ matches: q === '(pointer: coarse)', media: q, addEventListener() {}, removeEventListener() {} }))
    try {
      renderWithProviders(<Harness searchable />)
      await user.click(trigger())
      expect(document.activeElement).toBe(screen.getByRole('listbox'))
    } finally {
      vi.unstubAllGlobals()
    }
  })
  it('passes the search input mode to the search box', async () => {
    const user = userEvent.setup()
    renderWithProviders(<Picker ariaLabel="Estimate" value="" options={OPTIONS} onChange={() => {}} searchable searchInputMode="decimal">x</Picker>)
    await user.click(screen.getByRole('button', { name: 'Estimate' }))
    expect(document.querySelector('.menu-search')?.getAttribute('inputmode')).toBe('decimal')
  })

  it('multi-select keeps the menu open, toggles and checks every selected value', async () => {
    const user = userEvent.setup()
    function Multi() {
      const [sel, setSel] = useState<string[]>(['low'])
      return (
        <Picker ariaLabel="Tags" value="" multi={sel} options={OPTIONS} onChange={(v) => setSel((s) => (s.includes(v) ? s.filter((x) => x !== v) : [...s, v]))}>
          <span>{sel.join(',') || 'none'}</span>
        </Picker>
      )
    }
    renderWithProviders(<Multi />)
    await user.click(screen.getByRole('button', { name: 'Tags' }))
    expect(screen.getByRole('listbox').getAttribute('aria-multiselectable')).toBe('true')
    await user.click(screen.getByRole('option', { name: 'High' }))
    await user.click(screen.getByRole('option', { name: 'Low' }))
    expect(screen.getByRole('listbox')).toBeTruthy()
    expect(screen.getByRole('option', { name: 'High' }).getAttribute('aria-selected')).toBe('true')
    expect(screen.getByRole('option', { name: 'Low' }).getAttribute('aria-selected')).toBe('false')
    expect(screen.getByRole('button', { name: 'Tags' }).textContent).toBe('high')
  })

  it('multi-select by keyboard: Enter toggles, clears the search, keeps focus and highlight; Escape closes', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    renderWithProviders(<Picker ariaLabel="Tags" value="" multi={[]} searchable options={OPTIONS} onChange={onChange}><span>tags</span></Picker>)
    await user.click(screen.getByRole('button', { name: 'Tags' }))
    const search = screen.getByRole('textbox')
    await user.type(search, 'hig')
    await user.keyboard('{Enter}')
    expect(onChange).toHaveBeenLastCalledWith('high')
    expect((search as HTMLInputElement).value).toBe('')
    expect(document.activeElement).toBe(search)
    expect(screen.getByRole('option', { name: 'High' }).className).toContain('sel')
    await user.keyboard('{ArrowUp}{Enter}')
    expect(onChange).toHaveBeenLastCalledWith('medium')
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('listbox')).toBeNull()
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Tags' }))
  })
})
