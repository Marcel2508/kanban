// @vitest-environment jsdom
import { act, renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api'
import { I18nProvider } from '../i18n'
import { useRun, useSubmit } from './useRun'

const toast = vi.hoisted(() => vi.fn())
vi.mock('../components/ui/toast', () => ({ toast }))

const wrapper = ({ children }: { children: ReactNode }) => <I18nProvider lang="en">{children}</I18nProvider>

beforeEach(() => toast.mockClear())
afterEach(() => vi.restoreAllMocks())

describe('useRun', () => {
  it('returns the value and toasts the success message', async () => {
    const { result } = renderHook(() => useRun(), { wrapper })
    const a = await result.current(async () => 42, 'Done')
    expect(a).toEqual({ ok: true, value: 42 })
    expect(toast).toHaveBeenCalledWith('Done')
  })

  it('stays quiet on success without a message', async () => {
    const { result } = renderHook(() => useRun(), { wrapper })
    await result.current(async () => 'x')
    expect(toast).not.toHaveBeenCalled()
  })

  it('never throws: a failure becomes an error toast with the translated message', async () => {
    const { result } = renderHook(() => useRun(), { wrapper })
    const a = await result.current(async () => { throw new ApiError(403, 'forbidden', 'nope') }, 'Done')
    expect(a).toEqual({ ok: false })
    expect(toast).toHaveBeenCalledTimes(1)
    expect(toast.mock.calls[0][1]).toBe('err')
    expect(toast.mock.calls[0][0]).not.toBe('Done')
  })
})

describe('useSubmit', () => {
  it('is busy while running and resolves true on success', async () => {
    const { result } = renderHook(() => useSubmit(), { wrapper })
    let finish!: () => void
    let done!: Promise<boolean>
    act(() => {
      done = result.current.submit(() => new Promise<void>((r) => { finish = r }))
    })
    expect(result.current.busy).toBe(true)
    await act(async () => {
      finish()
      expect(await done).toBe(true)
    })
    expect(result.current.busy).toBe(false)
    expect(result.current.error).toBeNull()
  })

  it('keeps the error inline (no toast) and clears it on the next attempt', async () => {
    const { result } = renderHook(() => useSubmit(), { wrapper })
    await act(async () => {
      expect(await result.current.submit(async () => { throw new ApiError(400, 'bad_request', 'bad') })).toBe(false)
    })
    expect(result.current.error).toBeTruthy()
    expect(result.current.busy).toBe(false)
    expect(toast).not.toHaveBeenCalled()
    await act(async () => {
      await result.current.submit(async () => {})
    })
    expect(result.current.error).toBeNull()
  })
})
