/**
 * Where to open an issue from a global place (search, notifications): on the current page as side panel
 * (?issue=KEY, other parameters kept) when that page belongs to the issue's project, so the backlog or
 * roadmap stays in the background; otherwise null (go to /i/KEY, which opens it on the project's board).
 */
export function issueHere(pathname: string, search: string, issueKey: string): string | null {
  const dash = issueKey.lastIndexOf('-')
  const m = /^\/p\/([^/]+)(\/|$)/.exec(pathname)
  if (dash < 1 || !m || segment(m[1]!).toUpperCase() !== issueKey.slice(0, dash).toUpperCase()) return null
  return pathname + withIssue(search, issueKey)
}

/** The search part opening issueKey in the panel, the page's other parameters kept (e.g. the roadmap's filters). */
export function withIssue(search: string, issueKey: string): string {
  const params = new URLSearchParams(search)
  params.set('issue', issueKey)
  return `?${params}`
}

/** The search part without the panel (?issue=KEY and its full screen flag), the page's other parameters kept. */
export function withoutPanel(search: string): string {
  const params = new URLSearchParams(search)
  params.delete('issue')
  params.delete('full')
  const s = params.toString()
  return s ? `?${s}` : ''
}

/** Where /i/KEY leads: the issue over its project's board, full screen when asked for (?full=1, a new tab). */
export function issueBoardUrl(projectKey: string, issueKey: string, search: string): string {
  const full = new URLSearchParams(search).get('full') === '1'
  return `/p/${encodeURIComponent(projectKey)}/board?issue=${encodeURIComponent(issueKey)}${full ? '&full=1' : ''}`
}

/** A decoded path segment; a malformed one (stray "%") stays as it is instead of throwing. */
function segment(s: string): string {
  try {
    return decodeURIComponent(s)
  } catch {
    return s
  }
}

/** Address of an issue opened in a new tab: /i/KEY, shown full screen (?full=1, see Layout). */
export const newTabUrl = (issueKey: string) => `/i/${encodeURIComponent(issueKey)}?full=1`

type ClickLike = { metaKey: boolean; ctrlKey: boolean; button: number }

/** Whether a click asks for a new tab: ⌘/Ctrl-click or the middle button. */
export const wantsNewTab = (e: ClickLike) => e.metaKey || e.ctrlKey || e.button === 1

/** Opens the issue in a new tab (full screen, see newTabUrl). */
export const openIssueInNewTab = (issueKey: string) => void window.open(newTabUrl(issueKey), '_blank', 'noopener')

/**
 * Mouse handlers for an element that is no link but opens something (board card, backlog row, search hit,
 * notification): `open(newTab)` with newTab for ⌘/Ctrl-click or a middle click.
 */
export function newTabClickProps(open: (newTab: boolean) => void) {
  return {
    onClick: (e: ClickLike) => open(wantsNewTab(e)),
    onAuxClick: (e: ClickLike) => { if (e.button === 1) open(true) },
    // a middle press would otherwise start the browser's autoscroll
    onMouseDown: (e: ClickLike & { preventDefault: () => void }) => { if (e.button === 1) e.preventDefault() },
  }
}

/** newTabClickProps for an issue: a plain click calls `open`, the others open the issue in a new tab. */
export function issueClickProps(issueKey: string, open: () => void) {
  return newTabClickProps((newTab) => (newTab ? openIssueInNewTab(issueKey) : open()))
}
