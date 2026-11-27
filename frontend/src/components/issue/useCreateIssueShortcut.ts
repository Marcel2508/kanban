import { useState } from 'react'
import { APP_EVENTS, useWindowEvent } from '../../hooks/useWindowEvent'

/** "Create issue" dialog state that also opens on the global C shortcut (when allowed). */
export function useCreateIssueDialog(canCreate: boolean): [boolean, (open: boolean) => void] {
  const [open, setOpen] = useState(false)
  useWindowEvent(APP_EVENTS.createIssue, () => { if (canCreate) setOpen(true) })
  return [open, setOpen]
}
