/**
 * Where to open an issue from a global place (search, notifications): on the current page as side panel
 * (?issue=KEY, other parameters kept) when that page belongs to the issue's project, so the backlog or
 * roadmap stays in the background; otherwise null (go to /i/KEY, which opens it on the project's board).
 */
export function issueHere(pathname: string, search: string, issueKey: string): string | null {
  const project = issueKey.slice(0, issueKey.lastIndexOf('-')).toUpperCase()
  const m = /^\/p\/([^/]+)(\/|$)/.exec(pathname)
  if (!project || !m || decodeURIComponent(m[1]!).toUpperCase() !== project) return null
  const params = new URLSearchParams(search)
  params.set('issue', issueKey)
  return `${pathname}?${params}`
}
