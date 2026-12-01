import { useRef } from 'react'
import { useNavigate } from 'react-router'
import { APP_EVENTS, useWindowEvent } from '../../hooks/useWindowEvent'
import { isTypingEvent, overlayOpen } from '../../lib/keyboard'

/** Max delay between "g" and the second key of a go-to chord. */
const CHORD_MS = 900
const GO_TO: Record<string, 'board' | 'backlog' | 'roadmap' | 'settings'> = { b: 'board', l: 'backlog', r: 'roadmap', s: 'settings' }

/**
 * App-wide keyboard shortcuts: ⌘/Ctrl+K search, C new issue, / filter, ? help,
 * G then B/L/R/S navigation. Single-key shortcuts never fire while typing or while a
 * dialog/menu is open.
 */
export function useGlobalShortcuts({ projectKey, onSearch, onHelp }: { projectKey: string | undefined; onSearch: () => void; onHelp: () => void }) {
  const navigate = useNavigate()
  const gPressed = useRef(0)

  useWindowEvent('keydown', (e) => {
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
      e.preventDefault()
      onSearch()
      return
    }
    if (e.metaKey || e.ctrlKey || e.altKey || e.defaultPrevented || isTypingEvent(e)) {
      gPressed.current = 0
      return
    }
    if (overlayOpen()) return
    const key = e.key
    if (Date.now() - gPressed.current < CHORD_MS && projectKey) {
      gPressed.current = 0
      const dest = GO_TO[key]
      if (dest) { e.preventDefault(); navigate(`/p/${projectKey}/${dest}`) }
      return
    }
    if (key === 'g') { gPressed.current = Date.now(); return }
    if (key === 'c') {
      e.preventDefault()
      window.dispatchEvent(new CustomEvent(APP_EVENTS.createIssue))
    } else if (key === '/') {
      const input = document.querySelector<HTMLInputElement>('[data-filter-input]')
      if (input) { e.preventDefault(); input.focus() }
    } else if (key === '?') {
      e.preventDefault()
      onHelp()
    }
  })
}
