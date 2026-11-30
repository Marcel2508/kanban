import { useSyncExternalStore } from 'react'
import type { Lang } from '../api/types'

// The language before sign-in: an explicit choice on this device (DE/EN switch), else the
// browser's language. Signed in, the profile language wins (see App).
const KEY = 'kanban.lang'
const listeners = new Set<() => void>()

function stored(): Lang | null {
  try {
    const v = localStorage.getItem(KEY)
    return v === 'de' || v === 'en' ? v : null
  } catch {
    return null
  }
}

/** The device language: the stored choice, else the browser's language (German → de, rest → en). */
export function deviceLang(): Lang {
  return stored() ?? (navigator.language?.toLowerCase().startsWith('de') ? 'de' : 'en')
}

export function setDeviceLang(lang: Lang) {
  try {
    localStorage.setItem(KEY, lang)
  } catch {
    // private mode: the choice only lasts for this page
  }
  listeners.forEach((l) => l())
}

export function useDeviceLang(): Lang {
  return useSyncExternalStore((cb) => { listeners.add(cb); return () => listeners.delete(cb) }, deviceLang)
}
