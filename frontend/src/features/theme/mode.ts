// Light / dark / system colour mode, chosen per device (localStorage). The resolved theme is set
// as <html data-theme="light|dark"> (plus the matching theme-color for the phone status bar);
// public/theme-init.js applies it before the first paint.

import { useSyncExternalStore } from 'react'

export type ColorMode = 'system' | 'light' | 'dark'
export const COLOR_MODES: ColorMode[] = ['system', 'light', 'dark']

const KEY = 'kanban:color-mode' // keep in sync with public/theme-init.js
const DARK_QUERY = '(prefers-color-scheme: dark)'
const listeners = new Set<() => void>()

export function getColorMode(): ColorMode {
  try {
    const v = localStorage.getItem(KEY)
    return v === 'light' || v === 'dark' ? v : 'system'
  } catch {
    return 'system'
  }
}

const systemDark = () => typeof window !== 'undefined' && !!window.matchMedia?.(DARK_QUERY).matches

/** The theme actually shown for a mode. */
export function resolveTheme(mode: ColorMode, prefersDark = systemDark()): 'light' | 'dark' {
  return mode === 'system' ? (prefersDark ? 'dark' : 'light') : mode
}

/** Status bar colour per theme (the mobile top bar, --sidebar); keep in sync with public/theme-init.js. */
export const THEME_COLORS = { light: '#f2f3f6', dark: '#121317' } as const

export function applyColorMode(mode: ColorMode = getColorMode()) {
  const theme = resolveTheme(mode)
  document.documentElement.setAttribute('data-theme', theme)
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', THEME_COLORS[theme])
}

export function setColorMode(mode: ColorMode) {
  try {
    if (mode === 'system') localStorage.removeItem(KEY)
    else localStorage.setItem(KEY, mode)
  } catch {
    // private mode etc.: still applies for this page view
  }
  applyColorMode(mode)
  listeners.forEach((l) => l())
}

/** Applies the saved mode and follows system changes while "system" is selected. Call once at start. */
export function initColorMode() {
  applyColorMode()
  window.matchMedia?.(DARK_QUERY).addEventListener?.('change', () => {
    if (getColorMode() === 'system') applyColorMode('system')
  })
  // another tab changed the mode
  window.addEventListener('storage', (e) => {
    if (e.key === KEY) {
      applyColorMode()
      listeners.forEach((l) => l())
    }
  })
}

function subscribe(l: () => void) {
  listeners.add(l)
  return () => { listeners.delete(l) }
}

/** Current colour mode and a setter (re-renders when it changes, also from other tabs). */
export function useColorMode(): [ColorMode, (m: ColorMode) => void] {
  const mode = useSyncExternalStore(subscribe, getColorMode, () => 'system' as ColorMode)
  return [mode, setColorMode]
}
