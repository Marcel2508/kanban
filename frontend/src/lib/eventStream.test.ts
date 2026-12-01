// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

class FakeSource {
  static CLOSED = 2
  static all: FakeSource[] = []
  readyState = 0 // connecting
  onopen: (() => void) | null = null
  onerror: (() => void) | null = null
  onmessage: ((m: { data: string }) => void) | null = null
  constructor(public url: string) {
    FakeSource.all.push(this)
  }
  close() {
    this.readyState = 2
  }
  open() {
    this.readyState = 1
    this.onopen?.()
  }
  /** an HTTP error: the browser closes the stream for good */
  fail() {
    this.readyState = 2
    this.onerror?.()
  }
  emit(data: object | string) {
    this.onmessage?.({ data: typeof data === 'string' ? data : JSON.stringify(data) })
  }
}
const live = () => FakeSource.all.filter((s) => s.readyState !== 2)
const last = () => FakeSource.all.at(-1)!
const flush = async () => { await Promise.resolve(); await Promise.resolve() }
let hidden = false
const setHidden = async (h: boolean) => {
  hidden = h
  document.dispatchEvent(new Event('visibilitychange'))
  await flush()
}
// fresh module state per test
const load = async () => (await import('./eventStream')).subscribeEvents

beforeEach(() => {
  vi.resetModules()
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  FakeSource.all = []
  hidden = false
  vi.stubGlobal('EventSource', FakeSource)
  Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => (hidden ? 'hidden' : 'visible') })
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('event stream', () => {
  it('shares one connection per tab; personal events reach everyone, project events their project', async () => {
    const subscribe = await load()
    const personal = vi.fn()
    const web = vi.fn()
    const offA = subscribe({ onEvent: personal })
    const offB = subscribe({ project: 'WEB', onEvent: web })
    await flush()
    expect(live().map((s) => s.url)).toEqual(['/api/events?project=WEB'])
    last().emit({ type: 'issue', issue_key: 'WEB-1' })
    last().emit('not json') // ignored
    expect(personal).toHaveBeenCalledWith({ type: 'issue', issue_key: 'WEB-1' })
    expect(web).toHaveBeenCalledTimes(1)
    // a page switch within the same task does not reconnect
    offB()
    const offD = subscribe({ project: 'WEB', onEvent: web })
    await flush()
    expect(FakeSource.all).toHaveLength(1)
    // a listener of another project gets the personal events, not this project's
    const ops = vi.fn()
    const offC = subscribe({ project: 'OPS', onEvent: ops })
    await flush()
    expect(FakeSource.all).toHaveLength(1) // the first project keeps the stream
    last().emit({ type: 'issue', issue_key: 'WEB-2' })
    last().emit({ type: 'notification' })
    expect(ops.mock.calls).toEqual([[{ type: 'notification' }]])
    offA(); offC(); offD()
    await flush()
    expect(live()).toHaveLength(0)
  })

  it('closes while the tab is hidden and catches up when shown; opens nothing while hidden', async () => {
    const subscribe = await load()
    hidden = true
    const onOpen = vi.fn()
    const off = subscribe({ onEvent: () => {}, onOpen })
    await flush()
    expect(live()).toHaveLength(0)
    await setHidden(false)
    expect(live()).toHaveLength(1)
    last().open()
    await setHidden(true)
    expect(live()).toHaveLength(0)
    await setHidden(false)
    last().open()
    expect(onOpen).toHaveBeenCalledTimes(2)
    off()
  })

  it('retries a failed stream with a growing delay and keeps notifications when the project fails', async () => {
    const subscribe = await load()
    const personal = vi.fn()
    const off = subscribe({ project: 'GONE', onEvent: personal })
    await flush()
    last().fail() // e.g. 502 while the server restarts
    expect(live()).toHaveLength(0)
    vi.advanceTimersByTime(3_000)
    await flush()
    expect(last().url).toBe('/api/events?project=GONE')
    last().fail() // still failing (e.g. 404: no access any more): drop the project
    vi.advanceTimersByTime(5_999)
    await flush()
    expect(live()).toHaveLength(0) // second delay is 6 s
    vi.advanceTimersByTime(1)
    await flush()
    expect(last().url).toBe('/api/events')
    last().open()
    last().emit({ type: 'notification' })
    expect(personal).toHaveBeenCalledWith({ type: 'notification' })
    // showing the tab again tries the project once more
    await setHidden(true)
    await setHidden(false)
    expect(last().url).toBe('/api/events?project=GONE')
    off()
  })

  it('a stream that opened and later failed is retried with its project', async () => {
    const subscribe = await load()
    const off = subscribe({ project: 'WEB', onEvent: () => {} })
    await flush()
    last().open()
    last().fail()
    vi.advanceTimersByTime(3_000)
    await flush()
    last().fail()
    vi.advanceTimersByTime(6_000)
    await flush()
    expect(last().url).toBe('/api/events?project=WEB') // only never-opened attempts count
    off()
  })
})
