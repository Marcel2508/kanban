import { useSyncExternalStore } from 'react'
import { isMobileLayout, MOBILE_MEDIA } from '../lib/viewport'

const subscribe = (cb: () => void) => {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return () => {}
  const mq = window.matchMedia(MOBILE_MEDIA)
  mq.addEventListener?.('change', cb)
  return () => mq.removeEventListener?.('change', cb)
}

/** Whether the mobile layout is active (updates when the window is resized or the phone turned). */
export function useMobileLayout(): boolean {
  return useSyncExternalStore(subscribe, isMobileLayout, () => false)
}
