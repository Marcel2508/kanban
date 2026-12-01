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
const field = () => screen.getByRole('combobox', { name: 'Due' }) as HTMLInputElement

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date(2026, 11, 1, 12)) // Tue 1 Dec 2026
})
afterEach(() => vi.useRealTimers())

describe('DatePicker', () => {
  it('shows the date in the field; a click opens a Monday-first month to pick from', () => {
    const onChange = vi.fn()
    renderWithProviders(<Field initial="2027-01-31" onChange={onChange} />)
    expect(field().value).toBe('31/01/2027')
    fireEvent.click(field())
    expect(screen.getByRole('dialog', { name: 'Due' })).toBeTruthy()
    expect(screen.getByText('January 2027')).toBeTruthy()
    expect(screen.getAllByRole('columnheader').map((h) => h.textContent)).toEqual(['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'])
    const cells = screen.getAllByRole('gridcell')
    expect(cells).toHaveLength(42)
    expect(cells[0]!.getAttribute('aria-label')).toBe('Monday, 28 December 2026')
    expect(day('Sunday, 31 January 2027').getAttribute('aria-selected')).toBe('true')
    fireEvent.click(day('Friday, 15 January 2027'))
    expect(onChange).toHaveBeenCalledWith('2027-01-15')
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(field().value).toBe('15/01/2027')
  })

  it('follows typing in the calendar; Enter takes the date, an invalid one reverts', () => {
    const onChange = vi.fn()
    renderWithProviders(<Field initial="2027-01-31" onChange={onChange} />)
    fireEvent.change(field(), { target: { value: '5.3.2027' } })
    // the calendar opened and moved to the typed day
    expect(screen.getByText('March 2027')).toBeTruthy()
    expect(day('Friday, 5 March 2027').className).toContain('hint')
    expect(onChange).not.toHaveBeenCalled()
    fireEvent.keyDown(field(), { key: 'Enter' })
    expect(onChange).toHaveBeenCalledWith('2027-03-05')
    expect(field().value).toBe('05/03/2027')
    expect(screen.queryByRole('dialog')).toBeNull()
    // impossible date: marked, and leaving the field restores the stored date
    fireEvent.change(field(), { target: { value: '31.2.2027' } })
    expect(field().getAttribute('aria-invalid')).toBe('true')
    fireEvent.blur(field())
    expect(field().value).toBe('05/03/2027')
    expect(onChange).toHaveBeenCalledTimes(1)
    // a valid date is taken when the field is left too
    fireEvent.change(field(), { target: { value: '2027-04-01' } })
    fireEvent.blur(field())
    expect(onChange).toHaveBeenLastCalledWith('2027-04-01')
  })

  it('moves with the keyboard in the calendar: days, weeks, months, years, week ends', () => {
    renderWithProviders(<Field initial="2027-01-31" />)
    fireEvent.keyDown(field(), { key: 'ArrowDown' })
    expect(document.activeElement?.getAttribute('aria-label')).toBe('Sunday, 31 January 2027')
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

  it('starts at today without a date; Today, limits, Remove and an emptied field', () => {
    const onChange = vi.fn()
    renderWithProviders(<Field min="2026-12-01" max="2026-12-24" onChange={onChange} />)
    expect(field().value).toBe('')
    expect(field().placeholder).toBe('DD/MM/YYYY')
    fireEvent.click(field())
    expect(screen.getByText('December 2026')).toBeTruthy()
    expect(day('Tuesday, 1 December 2026').getAttribute('aria-current')).toBe('date')
    expect(day('Monday, 30 November 2026').hasAttribute('disabled')).toBe(true)
    expect(day('Friday, 25 December 2026').hasAttribute('disabled')).toBe(true)
    expect(screen.queryByRole('button', { name: 'Remove' })).toBeNull() // nothing to remove yet
    // a typed date outside the limits is refused
    fireEvent.change(field(), { target: { value: '31.12.2026' } })
    expect(field().getAttribute('aria-invalid')).toBe('true')
    fireEvent.keyDown(field(), { key: 'Enter' })
    expect(onChange).not.toHaveBeenCalled()
    fireEvent.click(field())
    fireEvent.click(screen.getByRole('button', { name: 'Today' }))
    expect(onChange).toHaveBeenLastCalledWith('2026-12-01')
    fireEvent.click(field())
    fireEvent.click(screen.getByRole('button', { name: 'Remove' }))
    expect(onChange).toHaveBeenLastCalledWith('')
    // emptying the field removes the date as well
    fireEvent.click(field())
    fireEvent.click(screen.getByRole('button', { name: 'Today' }))
    fireEvent.change(field(), { target: { value: '' } })
    fireEvent.keyDown(field(), { key: 'Enter' })
    expect(onChange).toHaveBeenLastCalledWith('')
  })

  it('Escape closes the calendar (and drops typing), not the dialog around it; a click outside closes it too', () => {
    const onClose = vi.fn()
    renderWithProviders(<Modal title="Sprint" onClose={onClose}><Field initial="2027-01-31" /></Modal>)
    fireEvent.change(field(), { target: { value: '1.2' } })
    fireEvent.keyDown(field(), { key: 'Escape' })
    expect(screen.queryByRole('dialog', { name: 'Due' })).toBeNull()
    expect(field().value).toBe('31/01/2027')
    expect(onClose).not.toHaveBeenCalled()
    fireEvent.click(field())
    fireEvent.pointerDown(document.body)
    expect(screen.queryByRole('dialog', { name: 'Due' })).toBeNull()
  })
})
