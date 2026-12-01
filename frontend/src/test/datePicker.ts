import { fireEvent, screen } from '@testing-library/react'

/** Opens a DatePicker by its trigger and types a date into its text field (e.g. "2027-03-31" or "31.3.2027"). */
export function pickDate(trigger: HTMLElement, typed: string) {
  fireEvent.click(trigger)
  const input = screen.getByRole('textbox', { name: 'Type a date' })
  fireEvent.change(input, { target: { value: typed } })
  fireEvent.keyDown(input, { key: 'Enter' })
}
