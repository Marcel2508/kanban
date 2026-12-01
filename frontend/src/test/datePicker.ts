import { fireEvent } from '@testing-library/react'

/** Types a date into a DatePicker field (e.g. "2027-03-31" or "31.3.2027") and presses Enter. */
export function pickDate(field: HTMLElement, typed: string) {
  fireEvent.change(field, { target: { value: typed } })
  fireEvent.keyDown(field, { key: 'Enter' })
}
