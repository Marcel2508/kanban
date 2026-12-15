import { useCallback, useEffect, useRef, useState } from 'react'

export interface PointerDuringDrag<T> {
  start: () => void
  stop: () => void
  /** for the look: re-renders only when it changes */
  value: T
  /** for the drop: the latest value, also between renders */
  current: () => T
}

/**
 * What lies under the pointer (mouse or finger) during a drag, as `locate` (stable, e.g. useCallback)
 * sees it; `idle` (a primitive) before, after and outside drags. start/stop around the drag: listeners
 * never outlive it, nor the component.
 */
export function usePointerDuringDrag<T>(locate: (x: number, y: number) => T, idle: T): PointerDuringDrag<T> {
  const latest = useRef(idle)
  const [value, setValue] = useState(idle)
  const running = useRef<AbortController | null>(null)
  const stop = useCallback(() => {
    running.current?.abort()
    running.current = null
    latest.current = idle
    setValue(idle)
  }, [idle])
  const start = useCallback(() => {
    stop()
    const ctl = new AbortController()
    running.current = ctl
    const track = (x: number, y: number) => {
      const v = locate(x, y)
      if (Object.is(v, latest.current)) return
      latest.current = v
      setValue(v)
    }
    window.addEventListener('pointermove', (e) => track(e.clientX, e.clientY), { capture: true, signal: ctl.signal })
    window.addEventListener('touchmove', (e) => { const t = e.touches[0]; if (t) track(t.clientX, t.clientY) }, { capture: true, passive: true, signal: ctl.signal })
  }, [locate, stop])
  useEffect(() => () => running.current?.abort(), []) // unmounted mid-drag
  return { start, stop, value, current: () => latest.current }
}
