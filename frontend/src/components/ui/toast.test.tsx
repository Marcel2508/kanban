// @vitest-environment jsdom
import { act, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { toast, Toaster } from './toast'

afterEach(() => vi.useRealTimers())

describe('toast', () => {
  it('a message with a button runs it once and closes', () => {
    const run = vi.fn()
    render(<Toaster />)
    act(() => toast('WEB-3 is no longer in WEB-15', 'ok', { label: 'Undo', run }))
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(run).toHaveBeenCalledTimes(1)
    expect(screen.queryByText('WEB-3 is no longer in WEB-15')).toBeNull()
  })

  it('stays longer with a button (6 s) than without (2.5 s)', () => {
    vi.useFakeTimers()
    render(<Toaster />)
    act(() => {
      toast('plain')
      toast('with undo', 'ok', { label: 'Undo', run: () => {} })
    })
    act(() => { vi.advanceTimersByTime(3000) })
    expect(screen.queryByText('plain')).toBeNull()
    expect(screen.getByText('with undo')).toBeTruthy()
    act(() => { vi.advanceTimersByTime(3000) })
    expect(screen.queryByText('with undo')).toBeNull()
  })
})
