import { useMemo, useState } from 'react'
import { Link, useLocation } from 'react-router'
import { withIssue } from '../../lib/issueLink'
import { nextPanelState } from '../../components/layout/panelHistory'
import type { IssueDetail, ProjectData } from '../../api'
import { useInvalidate, useIssuesWithClosed, useProjects, useRun } from '../../hooks'
import { IssueRef } from '../../components/issue/IssueRef'
import { projectOfKey } from '../../lib/issueKeys'
import { useT, type TKey } from '../../i18n'
import { laneTone } from '../../lib/lanes'
import { Picker } from '../../components/Picker'
import { IconChevronDown, IconEyeOff, IconPlus, IconX, StatusDot } from '../../components/ui'
import { createLink, deleteLink, LINK_KINDS, type LinkKind } from './api'
import { IconLock } from './BlockedBadge'
import { computeBlocked, linksOf, useLinkCandidates, useProjectLinks } from './hooks'
import './links.css'

/**
 * Links section in the issue panel (blocks / blocked by / duplicates / relates), also to issues of other
 * projects the user can see: the link brings their title and status along (`foreign`).
 */
export default function IssueLinks({ issue, data, canEdit }: { issue: IssueDetail; data: ProjectData; canEdit: boolean }) {
  const t = useT()
  const location = useLocation()
  const run = useRun()
  const invalidate = useInvalidate()
  const projectKey = issue.project_key
  const links = useProjectLinks(projectKey)
  // With closed sprints: a link to a finished issue (e.g. an imported epic's children) still needs its title and status.
  const issues = useIssuesWithClosed(projectKey)
  const [adding, setAdding] = useState(false)
  const [kind, setKind] = useState<LinkKind>('relates')
  const projects = useProjects()
  const candidateIssues = useLinkCandidates(projectKey, projects.data, adding)

  const byId = useMemo(() => new Map((issues.data ?? []).map((i) => [i.id, i])), [issues.data])
  const entries = useMemo(() => linksOf(links.data ?? [], issue.id), [links.data, issue.id])
  const blockedBy = useMemo(
    () => computeBlocked(links.data ?? [], issues.data ?? [], data.lanes).get(issue.id) ?? [],
    [links.data, issues.data, data.lanes, issue.id],
  )

  if (!links.data || (entries.length === 0 && !canEdit)) return null

  // Both ends show the link (and the activity entry), so refresh both issues (and the other project's
  // links); an issue the user cannot see has nothing cached to refresh.
  const refresh = (otherKey: string, hidden?: boolean) => {
    invalidate.issueChanged(projectKey, issue.key)
    if (hidden) return
    invalidate.issue(otherKey)
    const otherProject = projectOfKey(otherKey)
    if (otherProject !== projectKey) invalidate.issues(otherProject)
  }

  const create = async (otherKey: string) => {
    if (!(await run(() => createLink(issue.key, otherKey, kind))).ok) return
    setAdding(false)
    refresh(otherKey)
  }

  const remove = async (id: number, otherKey: string, hidden?: boolean) => {
    if ((await run(() => deleteLink(id))).ok) refresh(otherKey, hidden)
  }

  const kindLabel = (k: LinkKind) => t(`links.kind.${k}` as TKey)
  // this project's issues first (newest first), then the other projects' (key prefixes tell them apart)
  const projectName = new Map((projects.data ?? []).map((p) => [p.key, p.name]))
  const candidates = candidateIssues.issues
    .filter(({ issue: i }) => i.id !== issue.id)
    .sort((a, b) => Number(b.project === projectKey) - Number(a.project === projectKey) || a.project.localeCompare(b.project) || b.issue.number - a.issue.number)
    .map(({ issue: i, project }) => ({
      value: i.key, label: `${i.key} · ${i.title}`, keywords: i.key,
      hint: project === projectKey ? undefined : projectName.get(project),
    }))

  // "no other issues" only once everything is loaded
  const noCandidates = candidates.length === 0 && !candidateIssues.loading

  return (
    <>
      {blockedBy.length > 0 && (
        <div className="links-banner" role="status">
          <IconLock size={14} />
          <span>{t('links.blockedBanner', { keys: blockedBy.join(', ') })}</span>
        </div>
      )}
      <h3 className="panel-h">
        {t('links.title')} {entries.length > 0 && <span className="count">{entries.length}</span>}
      </h3>
      {entries.length > 0 && (
        <div className="links-list">
          {LINK_KINDS.map((k) => {
            const rows = entries.filter((e) => e.kind === k)
            if (rows.length === 0) return null
            return (
              <div key={k} className="links-group">
                <div className="links-group-label">{kindLabel(k)}</div>
                <div className="links-rows">
                  {rows.map((e) => {
                    const f = e.foreign
                    let content
                    if (f?.hidden) {
                      // a project the user cannot see: its key and whether it is done, nothing to open
                      content = (
                        <span className="link-hidden" title={t('links.hiddenHint')}>
                          <IconEyeOff size={14} />
                          <span className="issue-key">{e.otherKey}</span>
                          <span className="link-title">{t('links.noAccess')}</span>
                          <span className="link-status">{t(f.done ? 'links.hiddenDone' : 'links.hiddenOpen')}</span>
                        </span>
                      )
                    } else {
                      const other = byId.get(e.otherId)
                      const lane = !f && other ? data.lanes.find((l) => l.id === other.lane_id) : undefined
                      const status = f ? f.status : lane?.name
                      const tone = f ? f.status_tone : lane ? laneTone(lane, data.lanes) : undefined
                      const body = (
                        <>
                          {tone && <span title={status}><StatusDot tone={tone} /></span>}
                          <span className="issue-key">{e.otherKey}</span>
                          <span className={`link-title ${(f ? f.done : lane?.is_done) ? 'done' : ''}`}>{f ? f.title : other?.title ?? ''}</span>
                          {f && <span className="link-project">{f.project_name}</span>}
                          {status && <span className="link-status">{status}</span>}
                        </>
                      )
                      content = f
                        ? <IssueRef issueKey={e.otherKey} className="link-open">{body}</IssueRef> // another project: like a search hit
                        : <Link to={withIssue(location.search, e.otherKey)} state={nextPanelState(location.state)}>{body}</Link>
                    }
                    return (
                      <div key={e.id} className={`link-row ${f?.hidden ? 'is-hidden' : ''}`}>
                        {content}
                        {canEdit && (
                          <button className="icon-btn" title={t('links.remove')} aria-label={t('links.remove')} onClick={() => remove(e.id, e.otherKey, f?.hidden)}>
                            <IconX />
                          </button>
                        )}
                      </div>
                    )
                  })}
                </div>
              </div>
            )
          })}
        </div>
      )}
      {canEdit && !adding && (
        <button className="link-btn links-add-btn" onClick={() => setAdding(true)}>
          <IconPlus /> {t('links.add')}
        </button>
      )}
      {canEdit && adding && (
        <div className="links-add">
          <Picker
            value={kind}
            ariaLabel={t('links.chooseType')}
            className="pill"
            options={LINK_KINDS.map((k) => ({ value: k, label: kindLabel(k) }))}
            onChange={(v) => setKind(v as LinkKind)}
          >
            <span className="label">{kindLabel(kind)}</span><span className="caret"><IconChevronDown /></span>
          </Picker>
          {noCandidates ? (
            <span className="muted small">{t('links.noIssues')}</span>
          ) : (
            <Picker
              value=""
              ariaLabel={t('links.chooseIssue')}
              className="pill"
              searchable
              width={360}
              searchPlaceholder={t('links.searchIssue')}
              options={candidates}
              onChange={create}
            >
              <span className="label">{t('links.chooseIssue')}</span><span className="caret"><IconChevronDown /></span>
            </Picker>
          )}
          <button className="btn btn-sm btn-ghost" onClick={() => setAdding(false)}>{t('app.cancel')}</button>
        </div>
      )}
    </>
  )
}
