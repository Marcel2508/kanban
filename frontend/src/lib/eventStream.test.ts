// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { subscribeEvents } from './eventStream'

class FakeSource {
  static CLOSED = 2
  static all: FakeSource[] = []
  readyState = 1
  onopen: (() => void) | null = null
  onmessage: ((m: { data: string }) => void) | null = null
  constructor(public url: string) {
    FakeSource.all.push(this)
  }
  close() {
    this.readyState = 2
  }
  emit(data: object) {
    this.onmessage?.({ data: JSON.stringify(data) })
  }
}
const open = () => FakeSource.all.filter((s) => s.readyState !== 2)
const tick = () => new Promise((r) => setTimeout(r, 0))
let hidden = false

beforeEach(() => {
  FakeSource.all = []
  hidden = false
  vi.stubGlobal('EventSource', FakeSource)
  Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => (hidden ? 'hidden' : 'visible') })
})
afterEach(() => vi.unstubAllGlobals())

describe('event stream', () => {
  it('shares one connection per tab for personal and project events', async () => {
    const personal = vi.fn()
    const project = vi.fn()
    const offA = subscribeEvents({ onEvent: personal })
    const offB = subscribeEvents({ project: 'WEB', onEvent: project })
    await tick()
    expect(open().map((s) => s.url)).toEqual(['/api/events?project=WEB'])
    open()[0]!.emit({ type: 'notification' })
    expect(personal).toHaveBeenCalledWith({ type: 'notification' })
    expect(project).toHaveBeenCalledWith({ type: 'notification' })
    // a page switch within the same task does not reconnect
    offB()
    const offC = subscribeEvents({ project: 'WEB', onEvent: project })
    await tick()
    expect(FakeSource.all).toHaveLength(1)
    // another project: a new stream for it; listeners of the old one get nothing from it
    offC()
    const other = vi.fn()
    const offD = subscribeEvents({ project: 'OPS', onEvent: other })
    await tick()
    expect(open().map((s) => s.url)).toEqual(['/api/events?project=OPS'])
    offA()
    offD()
    await tick()
    expect(open()).toHaveLength(0)
  })

  it('closes while the tab is hidden and catches up when it is shown again', async () => {
    const onOpen = vi.fn()
    const off = subscribeEvents({ onEvent: () => {}, onOpen })
    await tick()
    expect(open()).toHaveLength(1)
    hidden = true
    document.dispatchEvent(new Event('visibilitychange'))
    await tick()
    expect(open()).toHaveLength(0)
    hidden = false
    document.dispatchEvent(new Event('visibilitychange'))
    await tick()
    expect(open()).toHaveLength(1)
    open()[0]!.onopen?.()
    expect(onOpen).toHaveBeenCalledTimes(1)
    off()
    await tick()
  })
})
