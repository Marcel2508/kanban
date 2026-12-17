import { useEffect, useRef, useState } from 'react'

export type ToastKind = 'ok' | 'err'

/** A button in the message, e.g. "Undo"; the message closes when it is pressed. */
export interface ToastAction {
  label: string
  run: () => void
}

/** A message that stays until it is closed (or its action pressed); `closeLabel` names its × button. */
export interface ToastSticky {
  closeLabel: string
}

interface Item {
  id: number
  msg: string
  kind: ToastKind
  action?: ToastAction
  sticky?: ToastSticky
}

let pushToast: ((msg: string, kind: ToastKind, action?: ToastAction, sticky?: ToastSticky) => void) | null = null

/** Shows a short message at the bottom of the screen (needs a mounted <Toaster/>). */
export const toast = (msg: string, kind: ToastKind = 'ok', action?: ToastAction, sticky?: ToastSticky) => pushToast?.(msg, kind, action, sticky)

/** Errors stay longer so they can be read, a message with a button so it can be pressed. */
const duration = (kind: ToastKind, action?: ToastAction) => (kind === 'err' || action ? 6000 : 2500)

export function Toaster() {
  const [items, setItems] = useState<Item[]>([])
  const idRef = useRef(0)
  const remove = (id: number) => setItems((x) => x.filter((i) => i.id !== id))
  useEffect(() => {
    pushToast = (msg, kind, action, sticky) => {
      const id = ++idRef.current
      setItems((x) => [...x, { id, msg, kind, action, sticky }])
      if (!sticky) setTimeout(() => remove(id), duration(kind, action))
    }
    return () => { pushToast = null }
  }, [])
  return (
    <div className="toaster" role="status" aria-live="polite">
      {items.map(({ id, msg, kind, action, sticky }) => (
        <div key={id} className={`toast toast-${kind}`}>
          {msg}
          {action && <button type="button" className="toast-action" onClick={() => { remove(id); action.run() }}>{action.label}</button>}
          {sticky && <button type="button" className="toast-close" aria-label={sticky.closeLabel} title={sticky.closeLabel} onClick={() => remove(id)}>×</button>}
        </div>
      ))}
    </div>
  )
}
