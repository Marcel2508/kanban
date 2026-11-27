import { useMemo, useState } from 'react'
import { Link } from 'react-router'
import { useQueryClient } from '@tanstack/react-query'
import { del, post, type IssueDetail, type ProjectData } from '../../api'
import { useIssues } from '../../hooks'
import { errorText, useT, type TKey } from '../../i18n'
import { Picker } from '../../components/Picker'
import { IconChevronDown, IconPlus, IconX, laneTone, StatusDot, toast } from '../../components/ui'
import { LINK_KINDS, type LinkKind } from './api'
import { IconLock } from './BlockedBadge'
import { computeBlocked, linksOf, useProjectLinks } from './hooks'
import './links.css'

/** Links section in the issue panel (blocks / blocked by / duplicates / relates). */
export default function IssueLinks({ issue, data, canEdit }: { issue: IssueDetail; data: ProjectData; canEdit: boolean }) {
  const t = useT()
  const qc = useQueryClient()
  const projectKey = issue.project_key
  const links = useProjectLinks(projectKey)
  const issues = useIssues(projectKey)
  const [adding, setAdding] = useState(false)
  const [kind, setKind] = useState<LinkKind>('relates')

  const byId = useMemo(() => new Map((issues.data ?? []).map((i) => [i.id, i])), [issues.data])
  const entries = useMemo(() => linksOf(links.data ?? [], issue.id), [links.data, issue.id])
  const blockedBy = useMemo(
    () => computeBlocked(links.data ?? [], issues.data ?? [], data.lanes).get(issue.id) ?? [],
    [links.data, issues.data, data.lanes, issue.id],
  )

  if (!links.data || (entries.length === 0 && !canEdit)) return null

  const refresh = (otherKey?: string) => {
    qc.invalidateQueries({ queryKey: ['issues', projectKey] })
    qc.invalidateQueries({ queryKey: ['issue', issue.key] })
    if (otherKey) qc.invalidateQueries({ queryKey: ['issue', otherKey] })
  }

  const create = async (otherKey: string) => {
    try {
      await post(`/issues/${issue.key}/links`, { target_key: otherKey, type: kind })
      setAdding(false)
      refresh(otherKey)
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
  }

  const remove = async (id: number, otherKey: string) => {
    try {
      await del(`/links/${id}`)
      refresh(otherKey)
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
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
                        <Link to={`?issue=${e.otherKey}`}>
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
