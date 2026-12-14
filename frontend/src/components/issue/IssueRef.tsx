import type { ReactNode } from 'react'
import { useOpenIssue } from '../../hooks/useOpenIssue'
import { newTabUrl } from '../../lib/issueLink'

/** Whether rendered children are just this text (react-markdown passes a string or a one-element array). */
export function childrenAre(children: ReactNode, text: string | undefined): boolean {
  return children === text || (Array.isArray(children) && children.length === 1 && children[0] === text)
}

/**
 * A link to an issue mentioned in text (WEB-42). A plain click opens it like a search hit (side panel over
 * the current page of its project, else /i/KEY). ⌘/Ctrl/Shift/middle click keeps the browser's own
 * behaviour: the href opens the issue full screen in a new tab. `newTab` (an editor's preview, where
 * navigating would drop the draft) always opens a tab.
 */
export function IssueRef({ issueKey, children, newTab, className }: { issueKey: string; children?: ReactNode; newTab?: boolean; className?: string }) {
  const open = useOpenIssue()
  // The bare key reads like other keys (monospace); a link text of its own stays as written.
  const bare = children === undefined || childrenAre(children, issueKey)
  const cls = [className ?? 'issue-ref', bare && !className ? 'is-key' : ''].filter(Boolean).join(' ')
  if (newTab) {
    return <a href={newTabUrl(issueKey)} className={cls} target="_blank" rel="noopener noreferrer">{children ?? issueKey}</a>
  }
  return (
    <a
      href={newTabUrl(issueKey)}
      className={cls}
      onClick={(e) => {
        e.stopPropagation()
        if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return
        e.preventDefault()
        open(issueKey)
      }}
    >
      {children ?? issueKey}
    </a>
  )
}
