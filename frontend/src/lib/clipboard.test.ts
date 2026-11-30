// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { copyText } from './clipboard'

const exec = vi.fn(() => true)

afterEach(() => {
  vi.unstubAllGlobals()
  exec.mockClear()
})

describe('copyText', () => {
  it('uses the clipboard API in a secure context', async () => {
    const writeText = vi.fn(() => Promise.resolve())
    vi.stubGlobal('isSecureContext', true)
    vi.stubGlobal('navigator', { clipboard: { writeText } })
    expect(await copyText('a')).toBe(true)
    expect(writeText).toHaveBeenCalledWith('a')
  })

  it('falls back to execCommand over plain HTTP and cleans up', async () => {
    vi.stubGlobal('isSecureContext', false)
    document.execCommand = exec
    expect(await copyText('token')).toBe(true)
    expect(exec).toHaveBeenCalledWith('copy')
    expect(document.querySelector('textarea')).toBeNull()
  })

  it('falls back when the clipboard API is denied, and reports failure', async () => {
    vi.stubGlobal('isSecureContext', true)
    vi.stubGlobal('navigator', { clipboard: { writeText: () => Promise.reject(new Error('denied')) } })
    document.execCommand = vi.fn(() => false)
    expect(await copyText('x')).toBe(false)
  })
})
