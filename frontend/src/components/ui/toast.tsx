import { useEffect, useRef, useState } from 'react'

export type ToastKind = 'ok' | 'err'

let pushToast: ((msg: string, kind: ToastKind) => void) | null = null

/** Shows a short message at the bottom of the screen (needs a mounted <Toaster/>). */
export const toast = (msg: string, kind: ToastKind = 'ok') => pushToast?.(msg, kind)

/** Errors stay longer so they can be read. */
const DURATION: Record<ToastKind, number> = { ok: 2500, err: 6000 }

export function Toaster() {
  const [items, setItems] = useState<{ id: number; msg: string; kind: ToastKind }[]>([])
  const idRef = useRef(0)
  useEffect(() => {
    pushToast = (msg, kind) => {
      const id = ++idRef.current
      setItems((x) => [...x, { id, msg, kind }])
      setTimeout(() => setItems((x) => x.filter((i) => i.id !== id)), DURATION[kind])
    }
    return () => { pushToast = null }
  }, [])
  return (
    <div className="toaster" role="status" aria-live="polite">
      {items.map((i) => <div key={i.id} className={`toast toast-${i.kind}`}>{i.msg}</div>)}
    </div>
  )
}
