import { useMemo, useState } from 'react'
import { Link, useLocation } from 'react-router'
import { nextPanelState } from '../../components/layout/panelHistory'
import type { IssueDetail, ProjectData } from '../../api'
import { useInvalidate, useIssuesWithClosed, useRun } from '../../hooks'
import { useT, type TKey } from '../../i18n'
import { laneTone } from '../../lib/lanes'
import { Picker } from '../../components/Picker'
import { IconChevronDown, IconPlus, IconX, StatusDot } from '../../components/ui'
import { createLink, deleteLink, LINK_KINDS, type LinkKind } from './api'
import { IconLock } from './BlockedBadge'
import { computeBlocked, linksOf, useProjectLinks } from './hooks'
import './links.css'

/** Links section in the issue panel (blocks / blocked by / duplicates / relates). */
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

  const byId = useMemo(() => new Map((issues.data ?? []).map((i) => [i.id, i])), [issues.data])
  const entries = useMemo(() => linksOf(links.data ?? [], issue.id), [links.data, issue.id])
  const blockedBy = useMemo(
    () => computeBlocked(links.data ?? [], issues.data ?? [], data.lanes).get(issue.id) ?? [],
    [links.data, issues.data, data.lanes, issue.id],
  )

  if (!links.data || (entries.length === 0 && !canEdit)) return null

  // Both ends show the link (and the activity entry), so refresh both issues.
  const refresh = (otherKey: string) => {
    invalidate.issueChanged(projectKey, issue.key)
    invalidate.issue(otherKey)
  }

  const create = async (otherKey: string) => {
    if (!(await run(() => createLink(issue.key, otherKey, kind))).ok) return
    setAdding(false)
    refresh(otherKey)
  }

  const remove = async (id: number, otherKey: string) => {
    if ((await run(() => deleteLink(id))).ok) refresh(otherKey)
  }

  const kindLabel = (k: LinkKind) => t(`links.kind.${k}` as TKey)
  const candidates = (issues.data ?? [])
    .filter((i) => i.id !== issue.id)
    .sort((a, b) => b.number - a.number)
    .map((i) => ({ value: i.key, label: `${i.key} · ${i.title}`, keywords: i.key }))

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
                    const other = byId.get(e.otherId)
                    const lane = other ? data.lanes.find((l) => l.id === other.lane_id) : undefined
                    return (
                      <div key={e.id} className="link-row">
                        <Link to={`?issue=${e.otherKey}`} state={nextPanelState(location.state)}>
                          {lane && <span title={lane.name}><StatusDot tone={laneTone(lane, data.lanes)} /></span>}
                          <span className="issue-key">{e.otherKey}</span>
                          <span className={`link-title ${lane?.is_done ? 'done' : ''}`}>{other?.title ?? ''}</span>
                          {lane && <span className="link-status">{lane.name}</span>}
                        </Link>
                        {canEdit && (
                          <button className="icon-btn" title={t('links.remove')} aria-label={t('links.remove')} onClick={() => remove(e.id, e.otherKey)}>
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
          {candidates.length === 0 ? (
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
