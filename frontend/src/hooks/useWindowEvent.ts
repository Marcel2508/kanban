import { useEffect, useLayoutEffect, useRef } from 'react'

/** Subscribes to a window event; the latest handler is always used (no re-subscribe on render). */
export function useWindowEvent<K extends keyof WindowEventMap>(type: K, handler: (e: WindowEventMap[K]) => void, capture?: boolean): void
export function useWindowEvent(type: string, handler: (e: Event) => void, capture?: boolean): void
export function useWindowEvent(type: string, handler: (e: Event) => void, capture = false) {
  const ref = useRef(handler)
  useLayoutEffect(() => {
    ref.current = handler
  })
  useEffect(() => {
    const h = (e: Event) => ref.current(e)
    window.addEventListener(type, h, capture)
    return () => window.removeEventListener(type, h, capture)
  }, [type, capture])
}

/** App-wide custom events (decouple global shortcuts from pages). */
export const APP_EVENTS = {
  /** "C" shortcut: open the create-issue dialog of the current page */
  createIssue: 'kanban:create',
  /** an issue was deleted (detail: its key): the panel closes if it shows it or one of its subtasks */
  issueDeleted: 'kanban:issue-deleted',
} as const
