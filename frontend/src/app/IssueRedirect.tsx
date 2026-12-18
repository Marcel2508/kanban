import { useEffect } from 'react'
import { useLocation, useNavigate, useParams } from 'react-router'
import { Empty, Spinner } from '../components/ui'
import { useIssue } from '../hooks'
import { useT } from '../i18n'
import { issueBoardUrl } from '../lib/issueLink'

/** /i/WEB-12 → open the issue on its project's board (?full=1, a new tab: full screen; `full`: always). */
export default function IssueRedirect({ full }: { full?: boolean }) {
  const { issueKey } = useParams()
  const navigate = useNavigate()
  const { search } = useLocation()
  const t = useT()
  const issue = useIssue(issueKey)
  useEffect(() => {
    if (issue.data) navigate(issueBoardUrl(issue.data.project_key, issue.data.key, full ? '?full=1' : search), { replace: true })
  }, [issue.data, navigate, search, full])
  if (issue.isError) return <div className="page"><Empty>{t('app.notFound')}</Empty></div>
  return <div className="center-screen"><Spinner /></div>
}
