import { useLocation, useNavigate } from 'react-router'
import { nextPanelState } from '../components/layout/panelHistory'
import { issueHere } from '../lib/issueLink'

/**
 * Opens an issue from a global place (search, notifications): as side panel over the current page when
 * that page belongs to the issue's project (pushed like any other panel, so ✕ goes back), else via /i/KEY.
 */
export function useOpenIssue() {
  const navigate = useNavigate()
  const location = useLocation()
  return (issueKey: string) => {
    const here = issueHere(location.pathname, location.search, issueKey)
    if (here) navigate(here, { state: nextPanelState(location.state) })
    else navigate(`/i/${encodeURIComponent(issueKey)}`)
  }
}
