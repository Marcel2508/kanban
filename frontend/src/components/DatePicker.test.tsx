// @vitest-environment jsdom
import { fireEvent, screen } from '@testing-library/react'
import { useState } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderWithProviders } from '../test/render'
import { DatePicker } from './DatePicker'
import { Modal } from './ui'

function Field({ initial = '', min, max, onChange = () => {} }: { initial?: string; min?: string; max?: string; onChange?: (v: string) => void }) {
  const [v, setV] = useState(initial)
  return <DatePicker ariaLabel="Due" value={v} min={min} max={max} onChange={(x) => { setV(x); onChange(x) }} />
}

const day = (name: string) => screen.getByRole('gridcell', { name })

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date(2026, 11, 1, 12)) // Tue 1 Dec 2026
})
afterEach(() => vi.useRealTimers())

describe('DatePicker', () => {
  it('shows a Monday-first month around the date and picks a day', () => {
    const onChange = vi.fn()
    renderWithProviders(<Field initial="2027-01-31" onChange={onChange} />)
    const trigger = screen.getByRole('button', { name: 'Due: 31/01/2027' })
    fireEvent.click(trigger)
    expect(screen.getByRole('dialog', { name: 'Due' })).toBeTruthy()
    expect(screen.getByText('January 2027')).toBeTruthy()
    expect(screen.getAllByRole('columnheader').map((h) => h.textContent)).toEqual(['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'])
    const cells = screen.getAllByRole('gridcell')
    expect(cells).toHaveLength(42)
    expect(cells[0]!.getAttribute('aria-label')).toBe('Monday, 28 December 2026')
    expect(day('Sunday, 31 January 2027').getAttribute('aria-selected')).toBe('true')
    expect(document.activeElement).toBe(day('Sunday, 31 January 2027'))
    fireEvent.click(day('Friday, 15 January 2027'))
    expect(onChange).toHaveBeenCalledWith('2027-01-15')
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.getByRole('button', { name: 'Due: 15/01/2027' })).toBe(document.activeElement)
  })

  it('moves with the keyboard: days, weeks, months, years, week ends', () => {
    renderWithProviders(<Field initial="2027-01-31" />)
    fireEvent.click(screen.getByRole('button', { name: /^Due/ }))
    const key = (k: string, shiftKey = false) => fireEvent.keyDown(document.activeElement!, { key: k, shiftKey })
    key('ArrowRight')
    expect(document.activeElement?.getAttribute('aria-label')).toBe('Monday, 1 February 2027')
    expect(screen.getByText('February 2027')).toBeTruthy()
    key('ArrowDown')
    expect(document.activeElement?.getAttribute('aria-label')).toBe('Monday, 8 February 2027')
    key('End')
    expect(document.activeElement?.getAttribute('aria-label')).toBe('Sunday, 14 February 2027')
    key('PageUp')
    expect(document.activeElement?.getAttribute('aria-label')).toBe('Thursday, 14 January 2027')
    key('PageDown', true)
    expect(document.activeElement?.getAttribute('aria-label')).toBe('Friday, 14 January 2028')
    key('Home')
    expect(document.activeElement?.getAttribute('aria-label')).toBe('Monday, 10 January 2028')
  })

  it('opens at today without a date; Today, typed dates, limits and Remove', () => {
    const onChange = vi.fn()
    renderWithProviders(<Field min="2026-12-01" max="2026-12-24" onChange={onChange} />)
    expect(screen.getByRole('button', { name: 'Due' }).textContent).toBe('Pick a date')
    fireEvent.click(screen.getByRole('button', { name: 'Due' }))
    expect(document.activeElement?.getAttribute('aria-label')).toBe('Tuesday, 1 December 2026')
    expect(day('Tuesday, 1 December 2026').getAttribute('aria-current')).toBe('date')
    expect(day('Monday, 30 November 2026').hasAttribute('disabled')).toBe(true)
    expect(day('Friday, 25 December 2026').hasAttribute('disabled')).toBe(true)
    expect(screen.queryByRole('button', { name: 'Remove' })).toBeNull() // nothing to remove yet
    // a typed date outside the limits is refused, one inside is taken
    const typed = screen.getByRole('textbox', { name: 'Type a date' })
    fireEvent.change(typed, { target: { value: '31.12.2026' } })
    fireEvent.keyDown(typed, { key: 'Enter' })
    expect(typed.getAttribute('aria-invalid')).toBe('true')
    fireEvent.change(typed, { target: { value: '24/12/26' } })
    fireEvent.keyDown(typed, { key: 'Enter' })
    expect(onChange).toHaveBeenLastCalledWith('2026-12-24')
    fireEvent.click(screen.getByRole('button', { name: /^Due/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Today' }))
    expect(onChange).toHaveBeenLastCalledWith('2026-12-01')
    fireEvent.click(screen.getByRole('button', { name: /^Due/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Remove' }))
    expect(onChange).toHaveBeenLastCalledWith('')
    expect(screen.getByRole('button', { name: 'Due' }).textContent).toBe('Pick a date')
  })

  it('Escape closes the calendar, not the dialog around it; a click outside closes it too', () => {
    const onClose = vi.fn()
    renderWithProviders(<Modal title="Sprint" onClose={onClose}><Field initial="2027-01-31" /></Modal>)
    fireEvent.click(screen.getByRole('button', { name: /^Due/ }))
    fireEvent.keyDown(document.activeElement!, { key: 'Escape' })
    expect(screen.queryByRole('dialog', { name: 'Due' })).toBeNull()
    expect(onClose).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: /^Due/ }))
    fireEvent.pointerDown(document.body)
    expect(screen.queryByRole('dialog', { name: 'Due' })).toBeNull()
  })
})
