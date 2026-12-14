import { useEffect, useRef, useState } from 'react'

export type ToastKind = 'ok' | 'err'

/** A button in the message, e.g. "Undo"; the message closes when it is pressed. */
export interface ToastAction {
  label: string
  run: () => void
}

interface Item {
  id: number
  msg: string
  kind: ToastKind
  action?: ToastAction
}

let pushToast: ((msg: string, kind: ToastKind, action?: ToastAction) => void) | null = null

/** Shows a short message at the bottom of the screen (needs a mounted <Toaster/>). */
export const toast = (msg: string, kind: ToastKind = 'ok', action?: ToastAction) => pushToast?.(msg, kind, action)

/** Errors stay longer so they can be read, a message with a button so it can be pressed. */
const duration = (kind: ToastKind, action?: ToastAction) => (kind === 'err' || action ? 6000 : 2500)

export function Toaster() {
  const [items, setItems] = useState<Item[]>([])
  const idRef = useRef(0)
  const remove = (id: number) => setItems((x) => x.filter((i) => i.id !== id))
  useEffect(() => {
    pushToast = (msg, kind, action) => {
      const id = ++idRef.current
      setItems((x) => [...x, { id, msg, kind, action }])
      setTimeout(() => remove(id), duration(kind, action))
    }
    return () => { pushToast = null }
  }, [])
  return (
    <div className="toaster" role="status" aria-live="polite">
      {items.map(({ id, msg, kind, action }) => (
        <div key={id} className={`toast toast-${kind}`}>
          {msg}
          {action && <button type="button" className="toast-action" onClick={() => { remove(id); action.run() }}>{action.label}</button>}
        </div>
      ))}
    </div>
  )
}
