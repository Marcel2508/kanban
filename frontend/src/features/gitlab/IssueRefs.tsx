import { useQuery } from '@tanstack/react-query'
import { get, type IssueDetail } from '../../api'
import { formatDate, relativeTime, useLang, useT } from '../../i18n'
import type { GitLabSettings, IssueRef } from './api'
import './gitlab.css'

const IconMR = () => (
  <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" aria-hidden>
    <circle cx="4" cy="3.5" r="1.6" /><circle cx="4" cy="12.5" r="1.6" /><circle cx="12" cy="12.5" r="1.6" />
    <path d="M4 5.1v5.8M12 10.9V7.5a2.5 2.5 0 00-2.5-2.5H7M8.5 3.5L7 5l1.5 1.5" />
  </svg>
)
const IconCommit = () => (
  <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" aria-hidden>
    <circle cx="8" cy="8" r="2.6" /><path d="M1.5 8h3.9M10.6 8h3.9" />
  </svg>
)

function RefTitle({ r }: { r: IssueRef }) {
  // Only http(s) URLs reach the client (validated server-side); still guard here.
  const safe = /^https?:\/\//i.test(r.url)
  return safe
    ? <a className="gl-ref-title" href={r.url} target="_blank" rel="noopener noreferrer">{r.title || r.ext_id}</a>
    : <span className="gl-ref-title">{r.title || r.ext_id}</span>
}

/** Merge requests and commits referencing this issue (GitLab integration). */
export default function IssueRefs({ issue }: { issue: IssueDetail }) {
  const t = useT()
  const lang = useLang()
  const settings = useQuery({
    queryKey: ['gitlab', issue.project_key],
    queryFn: () => get<GitLabSettings>(`/projects/${issue.project_key}/gitlab`),
    staleTime: 60_000,
  })
  // Nested under ['issue', key] so live updates for the issue refresh the refs too.
  const refs = useQuery({
    queryKey: ['issue', issue.key, 'refs'],
    queryFn: () => get<IssueRef[]>(`/issues/${issue.key}/refs`),
  })
  const list = refs.data ?? []
  if (!settings.data?.enabled && list.length === 0) return null

  const mrs = list.filter((r) => r.kind === 'merge_request')
  const commits = list.filter((r) => r.kind === 'commit')

  return (
    <div className="gl-refs">
      <h3 className="panel-h">
        {t('gl.refs')} {list.length > 0 && <span className="count">{list.length}</span>}
      </h3>
      {list.length === 0 && <p className="muted small">{t('gl.noRefs', { key: issue.key })}</p>}
      {mrs.length > 0 && (
        <ul className="gl-ref-list" aria-label={t('gl.mergeRequests')}>
          {mrs.map((r) => (
            <li key={r.id} className="gl-ref">
              <span className={`gl-ref-ico gl-mr-${r.state || 'opened'}`}><IconMR /></span>
              <div className="gl-ref-main">
                <RefTitle r={r} />
                <span className="gl-ref-meta">
                  <span className="mono">{r.ext_id}</span>
                  {r.author && <> · {t('gl.by', { name: r.author })}</>}
                  {' · '}<span title={formatDate(r.updated_at, lang, true)}>{relativeTime(r.updated_at, lang)}</span>
                </span>
              </div>
              {r.state && <span className={`gl-state gl-state-${r.state}`}>{t(`gl.state.${r.state}`)}</span>}
            </li>
          ))}
        </ul>
      )}
      {commits.length > 0 && (
        <ul className="gl-ref-list" aria-label={t('gl.commits')}>
          {commits.map((r) => (
            <li key={r.id} className="gl-ref gl-commit">
              <span className="gl-ref-ico"><IconCommit /></span>
              <div className="gl-ref-main">
                <RefTitle r={r} />
                <span className="gl-ref-meta">
                  <span className="mono">{r.ext_id.slice(0, 8)}</span>
                  {r.author && <> · {r.author}</>}
                  {' · '}<span title={formatDate(r.created_at, lang, true)}>{relativeTime(r.created_at, lang)}</span>
                </span>
              </div>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
