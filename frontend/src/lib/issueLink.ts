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

/** A decoded path segment; a malformed one (stray "%") stays as it is instead of throwing. */
function segment(s: string): string {
  try {
    return decodeURIComponent(s)
  } catch {
    return s
  }
}
