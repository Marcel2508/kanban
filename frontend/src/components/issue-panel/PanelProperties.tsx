import { useMemo, useRef, type ReactNode } from 'react'
import type { IssueDetail, IssuePatch, Priority, ProjectData } from '../../api'
import { useIssues, useIssuesWithClosed, useMeData } from '../../hooks'
import { formatDate, relativeTime, useLang, useT } from '../../i18n'
import { memberName } from '../../lib/format'
import { epicIndex, isEpic, releaseStart } from '../../lib/epics'
import { formatEstimate, sumEstimates } from '../../lib/estimates'
import { laneTone } from '../../lib/lanes'
import { EstimatePicker, VersionPicker } from '../issue/IssueFields'
import { LabelPicker } from '../issue/Labels'
import { TypeIcon, TypePicker } from '../issue/Types'
import { confirmJoinActiveSprint, joinsActiveSprint } from '../sprint/joinActiveSprint'
import { assigneeOptions, priorityOptions, sprintOptions, statusOptions } from '../issue/options'
import { Picker } from '../Picker'
import { confirmDialog } from '../Dialog'
import { Avatar, IconChevronDown, IconTarget, IconX, PriorityIcon, StatusDot } from '../ui'
import { DatePicker } from '../DatePicker'
import { CustomerProps, customerOf } from '../../features/support/CustomerTicket'

interface Props {
  issue: IssueDetail
  data: ProjectData
  canEdit: boolean
  /** resolves once the change is saved (true) or failed (false) */
  update: (body: IssuePatch) => Promise<boolean | void> | void
}

/** Status/priority/assignee pills directly under the title. */
export function QuickProperties({ issue, data, canEdit, update }: Props) {
  const t = useT()
  const me = useMeData()
  const lane = data.lanes.find((l) => l.id === issue.lane_id)
  const assigneeName = memberName(data.members, issue.assignee_id)
  const isMember = data.members.some((m) => m.user_id === me.user.id)
  return (
    <div className="panel-quick">
      {(data.issue_types.length > 0 || issue.type_id != null) && (
        <TypePicker types={data.issue_types} noEpic={issue.subtask_count > 0} disabled={!canEdit} value={issue.type_id} onChange={async (v) => {
          const wasEpic = isEpic(issue, data.issue_types)
          const toEpic = data.issue_types.some((x) => x.id === v && x.is_epic)
          // An epic that becomes another type lets go of its issues and dates, a customer ticket of
          // its customer: ask first, in one dialog.
          const customer = customerOf(issue, data)
          if (wasEpic && !toEpic) {
            const lost = [
              customer && t('support.typeMessage', { customer: customer.name }),
              issue.child_count > 0 ? t('issue.unEpicMessage', { n: issue.child_count }) : (issue.start_date || issue.target_date) && t('issue.unEpicDatesMessage'),
            ].filter(Boolean).join(' ')
            if (lost && !(await confirmDialog({
              title: customer ? t('support.typeTitle') : t('issue.unEpicTitle'), message: lost, confirmLabel: t('issue.unEpicConfirm'), danger: !!customer,
            }))) return
          }
          // Becoming an epic takes the issue out of its sprint, parent and epic: ask first.
          const openSprint = data.sprints.some((s) => s.id === issue.sprint_id && s.state !== 'closed')
          if (!wasEpic && toEpic && (openSprint || issue.parent_id !== null || issue.epic_id !== null)
            && !(await confirmDialog({ title: t('issue.toEpicTitle'), message: t('issue.toEpicMessage'), confirmLabel: t('issue.unEpicConfirm') }))) return
          update({ type_id: v })
        }} />
      )}
      <Picker className="status-pill" ariaLabel={t('issue.status')} disabled={!canEdit} value={String(issue.lane_id)} options={statusOptions(data.lanes)} onChange={(v) => update({ lane_id: Number(v) })}>
        {lane && <StatusDot tone={laneTone(lane, data.lanes)} />}<span className="label">{lane?.name}</span><span className="caret"><IconChevronDown /></span>
      </Picker>
      <Picker className="pill" ariaLabel={t('issue.priority')} disabled={!canEdit} value={issue.priority} options={priorityOptions(t)} onChange={(v) => update({ priority: v as Priority })}>
        <PriorityIcon p={issue.priority} /><span className="label">{t(`prio.${issue.priority}`)}</span><span className="caret"><IconChevronDown /></span>
      </Picker>
      <Picker className="pill" ariaLabel={t('issue.assignee')} searchable disabled={!canEdit} value={issue.assignee_id ? String(issue.assignee_id) : ''} options={assigneeOptions(data.members, t, issue.assignee_id, me.user.id)} onChange={(v) => update({ assignee_id: v ? Number(v) : null })}>
        <Avatar id={issue.assignee_id} name={assigneeName} size={18} /><span className="label">{assigneeName || t('issue.unassigned')}</span><span className="caret"><IconChevronDown /></span>
      </Picker>
      {canEdit && isMember && issue.assignee_id !== me.user.id && (
        <button className="link-btn" onClick={() => update({ assignee_id: me.user.id })}>{t('issue.assignMe')}</button>
      )}
    </div>
  )
}

/** Property list: estimate, version, sprint, parent, epic, reporter, dates (epics: start/target instead of sprint and parent). */
export function PropertyList({ issue, data, canEdit, update }: Props) {
  const t = useT()
  const lang = useLang()
  const allIssues = useIssues(issue.project_key)
  // Possible parents: other top-level issues, newest first.
  const parentCandidates = useMemo(
    () => (allIssues.data ?? []).filter((i) => i.parent_id === null && i.id !== issue.id && !isEpic(i, data.issue_types)).sort((a, b) => b.number - a.number),
    [allIssues.data, issue.id, data.issue_types],
  )
  const currentSprint = data.sprints.find((s) => s.id === issue.sprint_id)
  // a customer ticket opened in the portal: the reporter is an account of its customer, not a member
  const customer = customerOf(issue, data)
  const reporterAccount = customer?.accounts.find((a) => a.id === issue.reporter_id)
  const reporter = memberName(data.members, issue.reporter_id) || reporterAccount?.name || ''
  const epicMode = isEpic(issue, data.issue_types)
  const epicType = data.issue_types.find((x) => x.is_epic)
  // Issues of a closed sprint (and their parents) are not in the default list: look them up with the closed ones.
  const inClosedSprint = data.sprints.some((s) => s.id === issue.sprint_id && s.state === 'closed')
  const withClosed = useIssuesWithClosed(inClosedSprint && !epicMode && epicType ? issue.project_key : undefined)
  const epicSource = (inClosedSprint && withClosed.data) || allIssues.data
  const epics = useMemo(() => epicIndex(epicSource ?? [], data.issue_types), [epicSource, data.issue_types])
  const myEpicId = issue.parent_id === null ? issue.epic_id : epics.epicOf(issue)
  const myEpic = epics.epics.find((e) => e.id === myEpicId)
  const myEpicTitle = myEpic?.title ?? (issue.parent_id === null ? issue.epic_key : null)
  const children = issue.children ?? []

  return (
    <div className="props">
      <Prop label={t('label.label')} wide>
        <LabelPicker projectKey={issue.project_key} labels={data.labels} disabled={!canEdit} canCreate={canEdit} value={issue.label_ids ?? []} onChange={(ids) => update({ label_ids: ids })} />
      </Prop>
      {data.project.estimation !== 'none' && (
        <Prop label={t('est.label')}>
          {epicMode ? (
            // An epic is estimated by its issues.
            <span className="static">{t('issue.estimateSum', { sum: formatEstimate(sumEstimates(children), data.project.estimation) || '0', n: children.length })}</span>
          ) : (
            <EstimatePicker className="full" mode={data.project.estimation} disabled={!canEdit} value={issue.estimate} onChange={(v) => update({ estimate: v })} />
          )}
        </Prop>
      )}
      <Prop label={epicMode ? t('issue.targetVersion') : t('version.label')}>
        <VersionPicker className="full" projectKey={issue.project_key} versions={data.versions} disabled={!canEdit} canCreate={canEdit} value={issue.version_id} onChange={(v) => update({ version_id: v })} />
      </Prop>
      {epicMode && (
        <>
          <Prop label={t('issue.start')}>
            <StartField issue={issue} data={data} canEdit={canEdit} update={update} />
          </Prop>
          <Prop label={t('issue.target')}>
            <DateField value={issue.target_date} min={issue.start_date} disabled={!canEdit} ariaLabel={t('issue.target')} onSave={async (v) => { await update({ target_date: v }) }} />
          </Prop>
          <CustomerProps issue={issue} data={data} canEdit={canEdit} update={update} Prop={Prop} />
        </>
      )}
      {!epicMode && epicType && (
        <Prop label={t('issue.epic')}>
          {issue.parent_id ? (
            // Subtasks belong to their parent's epic.
            <span className="static epic-via">
              {myEpicTitle ? (
                <>
                  <TypeIcon type={epicType} /><span className="label">{myEpicTitle}</span>
                  {issue.parent_key && <span className="muted small">{t('issue.epicViaParent', { key: issue.parent_key })}</span>}
                </>
              ) : t('issue.noEpic')}
            </span>
          ) : (
            <Picker
              className="full"
              ariaLabel={t('issue.epic')}
              searchable
              searchPlaceholder={t('issue.epicSearch')}
              width={360}
              disabled={!canEdit}
              value={issue.epic_id ? String(issue.epic_id) : ''}
              options={[
                { value: '', label: t('issue.noEpic') },
                ...epics.epics.map((e) => ({ value: String(e.id), label: e.title, hint: `${e.child_done}/${e.child_count} · ${e.key}`, keywords: e.key, icon: <TypeIcon type={epicType} /> })),
              ]}
              onChange={(v) => update({ epic_id: v ? Number(v) : null })}
            >
              {myEpicTitle && <TypeIcon type={epicType} />}<span className="label">{myEpicTitle ?? t('issue.noEpic')}</span><span className="caret"><IconChevronDown /></span>
            </Picker>
          )}
        </Prop>
      )}
      {!epicMode && data.project.use_sprints && (
        <Prop label={t('issue.sprint')}>
          {issue.parent_id ? (
            // Subtasks always follow their parent's sprint.
            <span className="static"><IconTarget />{currentSprint?.name ?? t('issue.noSprint')}</span>
          ) : (
            <Picker className="full" ariaLabel={t('issue.sprint')} disabled={!canEdit} value={issue.sprint_id ? String(issue.sprint_id) : ''} options={sprintOptions(data.sprints, t, issue.sprint_id)} onChange={async (v) => {
              const to = v ? Number(v) : null
              const joining = joinsActiveSprint(data.sprints, issue.sprint_id, to)
              if (joining && !(await confirmJoinActiveSprint(t, joining))) return
              update({ sprint_id: to })
            }}>
              <IconTarget /><span className="label">{currentSprint?.name ?? t('issue.noSprint')}</span><span className="caret"><IconChevronDown /></span>
            </Picker>
          )}
        </Prop>
      )}
      {issue.subtask_count === 0 && !epicMode && (
        // Only one level of nesting: issues with subtasks cannot get a parent; epics never have one.
        <Prop label={t('issue.parent')}>
          <Picker
            className="full"
            ariaLabel={t('issue.parent')}
            searchable
            width={340}
            disabled={!canEdit}
            value={issue.parent_id ? String(issue.parent_id) : ''}
            options={[{ value: '', label: t('issue.noParent') }, ...parentCandidates.map((p) => ({ value: String(p.id), label: p.title, hint: p.key, keywords: p.key }))]}
            // a subtask that becomes an issue of its own keeps its parent's epic
            onChange={(v) => update(v ? { parent_id: Number(v) } : { parent_id: null, ...(issue.parent_id && myEpicId ? { epic_id: myEpicId } : {}) })}
          >
            <span className="label">{issue.parent_key ?? t('issue.noParent')}</span><span className="caret"><IconChevronDown /></span>
          </Picker>
        </Prop>
      )}
      <Prop label={t('issue.reporter')}>
        <span className="static" title={reporterAccount ? `${reporter} · ${customer?.name}` : undefined}>
          <Avatar id={issue.reporter_id} name={reporter || '?'} size={20} />
          {/* one line: name and (customer accounts) their company, shortened together */}
          <span className="static-text">
            {reporter || t('app.none')}
            {reporterAccount && <span className="muted"> · {customer?.name}</span>}
          </span>
        </span>
      </Prop>
      <Prop label={t('issue.created')}><span className="static" title={formatDate(issue.created_at, lang, true)}>{formatDate(issue.created_at, lang)}</span></Prop>
      <Prop label={t('issue.updated')}><span className="static" title={formatDate(issue.updated_at, lang, true)}>{relativeTime(issue.updated_at, lang)}</span></Prop>
    </div>
  )
}

function Prop({ label, children, wide }: { label: string; children: ReactNode; wide?: boolean }) {
  return (
    <div className={`prop ${wide ? 'wide' : ''}`}>
      <div className="prop-label">{label}</div>
      <div className="prop-value">{children}</div>
    </div>
  )
}

/** An epic's start: a date of its own, or "from the previous release" (computed from the versions). */
function StartField({ issue, data, canEdit, update }: Props) {
  const t = useT()
  const lang = useLang()
  const after = !!issue.start_after_release
  const computed = after ? releaseStart(issue.version_id, data.versions) : null
  return (
    <span className="start-field">
      {after ? (
        <span className="static">
          {computed ? (
            <span className="static-text">{formatDate(computed.date, lang)} <span className="muted small">{t('issue.startAfterReleaseOf', { v: computed.after.name })}</span></span>
          ) : (
            <span className="static-text muted">
              {issue.version_id === null ? t('issue.startAfterReleaseNoVersion')
                : !data.versions.find((v) => v.id === issue.version_id)?.release_date ? t('issue.startAfterReleaseNoDate')
                : t('issue.startAfterReleaseNone')}
            </span>
          )}
        </span>
      ) : (
        <DateField value={issue.start_date} max={issue.target_date} disabled={!canEdit} ariaLabel={t('issue.start')} onSave={async (v) => { await update({ start_date: v }) }} />
      )}
      <label className="check small">
        <input type="checkbox" checked={after} disabled={!canEdit} onChange={(e) => void update(e.target.checked ? { start_after_release: true } : { start_after_release: false, ...(computed && { start_date: computed.date }) })} />
        {t('issue.startAfterRelease')}
      </label>
    </span>
  )
}

/**
 * A date (YYYY-MM-DD) picked in the calendar; saved right away, one request at a time. It always shows
 * the stored value, so a refused date doesn't look saved.
 */
function DateField({ value, min, max, disabled, ariaLabel, onSave }: {
  value: string | null
  min?: string | null
  max?: string | null
  disabled?: boolean
  ariaLabel: string
  onSave: (v: string | null) => Promise<void> | void
}) {
  const t = useT()
  const sending = useRef(false)
  const save = async (v: string | null) => {
    if (sending.current) return
    sending.current = true
    try {
      await onSave(v)
    } finally {
      sending.current = false
    }
  }
  return (
    <span className="date-field">
      <DatePicker className="full" value={value ?? ''} min={min} max={max} disabled={disabled} ariaLabel={ariaLabel} onChange={(v) => save(v || null)} />
      {value && !disabled && (
        <button type="button" className="icon-btn" title={t('issue.clearDate')} aria-label={`${t('issue.clearDate')}: ${ariaLabel}`} onClick={() => save(null)}><IconX /></button>
      )}
    </span>
  )
}
