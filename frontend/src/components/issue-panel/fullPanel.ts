import { useState } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { useMobileLayout } from '../../hooks'

const KEY = 'kanban:panel-full'
/** Set in a tab once full screen was switched there: from then on ?full=1 (still in older history entries) no longer forces it. */
const SWITCHED = 'kanban:panel-full-switched'

function read(storage: () => Storage, key: string): boolean {
  try {
    return storage().getItem(key) === '1'
  } catch {
    return false // storage blocked
  }
}

function write(storage: () => Storage, key: string, on: boolean) {
  try {
    storage().setItem(key, on ? '1' : '0')
  } catch {
    // not remembered
  }
}

export interface FullPanel {
  /** the panel fills the page next to the sidebar */
  full: boolean
  /** phone layout: the panel always fills the screen, nothing to switch (and no tabs to open) */
  mobile: boolean
  toggle: () => void
}

/**
 * Whether the issue panel fills the page next to the sidebar. Remembered on this device; ?full=1 (an
 * issue opened in a new tab, see newTabUrl) shows it full screen until it is switched in that tab. Phones
 * always show the panel full width, so there is nothing to switch there.
 */
export function useFullPanel(): FullPanel {
  const [pref, setPref] = useState(() => read(() => localStorage, KEY))
  const [switched, setSwitched] = useState(() => read(() => sessionStorage, SWITCHED))
  const mobile = useMobileLayout()
  const location = useLocation()
  const navigate = useNavigate()
  const params = new URLSearchParams(location.search)
  const forced = params.get('full') === '1' && !switched
  const full = !mobile && (forced || pref)
  const toggle = () => {
    const next = !full
    write(() => localStorage, KEY, next)
    write(() => sessionStorage, SWITCHED, true)
    setPref(next)
    setSwitched(true)
    if (params.has('full')) {
      params.delete('full')
      navigate({ search: `?${params}` }, { replace: true, state: location.state })
    }
  }
  return { full, mobile, toggle }
}
