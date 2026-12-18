// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NEW_BUILD_EVENT, noteServerBuild, onChunkLoadError, resetBuildNotice, runningBuild } from './build'

afterEach(() => {
  resetBuildNotice()
  document.head.innerHTML = ''
})

describe('runningBuild', () => {
  it('names the entry script of a production build, nothing in the dev server', () => {
    expect(runningBuild()).toBeNull()
    document.head.innerHTML = '<script type="module" crossorigin src="/assets/index-AbC123.js"></script>'
    expect(runningBuild()).toBe('index-AbC123.js')
    document.head.innerHTML = '<script type="module" src="/src/main.tsx"></script>'
    expect(runningBuild()).toBeNull()
  })
})

describe('noteServerBuild', () => {
  it('announces another build on the server once, and nothing when either side is unknown', () => {
    const seen = vi.fn()
    window.addEventListener(NEW_BUILD_EVENT, seen)
    noteServerBuild('index-AbC123.js', 'index-AbC123.js')
    noteServerBuild(null, 'index-AbC123.js') // no build embedded in the server
    noteServerBuild('index-AbC123.js', null) // dev server
    expect(seen).not.toHaveBeenCalled()
    noteServerBuild('index-New456.js', 'index-AbC123.js')
    noteServerBuild('index-New456.js', 'index-AbC123.js')
    expect(seen).toHaveBeenCalledTimes(1)
    window.removeEventListener(NEW_BUILD_EVENT, seen)
  })
})

describe('onChunkLoadError', () => {
  it('reloads when the server ships another build, at most once per 30 s', async () => {
    const reload = vi.fn()
    const check = vi.fn(async () => 'index-New456.js')
    const opts = { storage: sessionStorage, reload, check, running: 'index-AbC123.js' }
    await onChunkLoadError({ ...opts, now: 1_000_000 })
    expect(reload).toHaveBeenCalledTimes(1)
    await onChunkLoadError({ ...opts, now: 1_010_000 })
    expect(reload).toHaveBeenCalledTimes(1)
    await onChunkLoadError({ ...opts, now: 1_040_000 })
    expect(reload).toHaveBeenCalledTimes(2)
  })

  it('leaves the error alone offline, with the same build or in the dev server', async () => {
    sessionStorage.clear()
    const reload = vi.fn()
    await onChunkLoadError({ reload, check: async () => null, running: 'index-AbC123.js', now: 2_000_000 })
    await onChunkLoadError({ reload, check: async () => 'index-AbC123.js', running: 'index-AbC123.js', now: 2_000_000 })
    await onChunkLoadError({ reload, check: async () => 'index-New456.js', running: null, now: 2_000_000 })
    expect(reload).not.toHaveBeenCalled()
  })
})
