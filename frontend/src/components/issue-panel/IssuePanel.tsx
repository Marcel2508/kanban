import { useState } from 'react'
import { Link, useLocation, useNavigate } from 'react-router'
import { openIssueInNewTab, withIssue } from '../../lib/issueLink'
import { nextPanelState } from '../layout/panelHistory'
import type { IssueDetail, ProjectData } from '../../api'
import IssueRefs from '../../features/gitlab/IssueRefs'
import IssueLinks from '../../features/links/IssueLinks'
import { useIssue, useMeData, useProject, useWindowEvent } from '../../hooks'
import { errorText, useT } from '../../i18n'
import { escapeLeavesField, isTypingEvent, overlayOpen } from '../../lib/keyboard'
import { Picker, type PickerOption } from '../Picker'
import { IconArrowUp, IconCopy, IconDots, IconExternal, IconEye, IconLink, IconMaximize, IconMinimize, IconTrash, IconX } from '../ui'
import { panelDragActive } from '../../features/panel-drop/panelDrop'
import type { FullPanel } from './fullPanel'
import { PanelLoading } from './PanelLoading'
import { ActivityList } from './ActivityList'
import { Attachments } from './Attachments'
import { Comments } from './Comments'
import { DescriptionEditor } from './DescriptionEditor'
import { PropertyList, QuickProperties } from './PanelProperties'
import { Subtasks } from './Subtasks'
import { EpicChildren } from './EpicChildren'
import { isEpic } from '../../lib/epics'
import { TitleEditor } from './TitleEditor'
import { useIssueActions } from './useIssueActions'
import { CustomerBanner, customerOf } from '../../features/support/CustomerTicket'


/**
 * Issue side panel (opened via ?issue=KEY), or full screen next to the sidebar (`full`). Lazy-loaded: it
 * pulls in the Markdown renderer and editor. Escape closes it and F switches full screen, unless a
 * dialog/menu is open or the user is typing.
 */
export default function IssuePanel({ issueKey, onClose, full }: { issueKey: string; onClose: () => void; full: FullPanel }) {
  const t = useT()
  const issue = useIssue(issueKey)
  const project = useProject(issue.data?.project_key)

  useWindowEvent('keydown', (e) => {
    if (e.defaultPrevented || overlayOpen()) return
    if (e.key === 'Escape') {
      if (!escapeLeavesField(e)) onClose()
      return
    }
    if (e.key.toLowerCase() === 'f' && !full.mobile && !e.repeat && !panelDragActive() && !e.metaKey && !e.ctrlKey && !e.altKey && !isTypingEvent(e)) {
      e.preventDefault()
      full.toggle()
    }
  })

  return (
    <aside className={`panel ${full.full ? 'full' : ''}`} aria-label={issueKey}>
      {issue.isError ? (
        <div className="panel-pad">
          <div className="panel-top" style={{ padding: 0, border: 0 }}><span /><button className="icon-btn" onClick={onClose}><IconX /></button></div>
          <p>{errorText(t, issue.error)}</p>
        </div>
      ) : !issue.data || !project.data ? (
        <PanelLoading onClose={onClose} />
      ) : (
        <PanelBody issue={issue.data} data={project.data} onClose={onClose} full={full} />
      )}
    </aside>
  )
}

function PanelBody({ issue, data, onClose, full }: { issue: IssueDetail; data: ProjectData; onClose: () => void; full: FullPanel }) {
  const t = useT()
  const location = useLocation()
  const me = useMeData()
  const canEdit = issue.role !== 'viewer'
  const [tab, setTab] = useState<'comments' | 'activity'>('comments')
  const actions = useIssueActions(issue, onClose)
  const watching = issue.watcher_ids.includes(me.user.id)
  const refresh = () => actions.refresh()
  const navigate = useNavigate()

  // phones have no tabs to speak of
  const more: PickerOption[] = !full.mobile ? [{ value: 'newTab', label: t('issue.openNewTab'), icon: <IconExternal /> }] : []
  if (canEdit) {
    more.push({ value: 'duplicate', label: t('issue.duplicate'), icon: <IconCopy /> })
    if (issue.subtask_count > 0) more.push({ value: 'duplicateAll', label: t('issue.duplicateWithSubtasks'), icon: <IconCopy /> })
    if (issue.parent_key) more.push({ value: 'detach', label: t('issue.detach'), icon: <IconArrowUp /> })
  }
  const onMore = async (v: string) => {
    if (v === 'newTab') return openIssueInNewTab(issue.key)
    if (v === 'detach') return actions.detach()
    const key = await actions.duplicate(v === 'duplicateAll')
    if (key) navigate(withIssue(location.search, key), { state: nextPanelState(location.state) })
  }

  return (
    <div className="panel-inner">
      <div className="panel-top">
        <div className={`panel-crumbs ${issue.parent_key ? 'nested' : ''}`}>
          <Link className="crumb-project" to={`/p/${issue.project_key}/board`}>{issue.project_key}</Link>
          {issue.parent_key && <><span>/</span><Link to={withIssue(location.search, issue.parent_key)} state={nextPanelState(location.state)}>{issue.parent_key}</Link></>}
          <span>/</span>
          <span className="issue-key strong">{issue.key}</span>
        </div>
        <div className="panel-actions">
          <button className={`icon-btn ${watching ? 'on' : ''}`} title={watching ? t('issue.unwatch') : t('issue.watch')} aria-pressed={watching} onClick={() => actions.toggleWatch(watching)}><IconEye /></button>
          <button className="icon-btn" title={t('app.copyLink')} onClick={actions.copyLink}><IconLink /></button>
          {!full.mobile && (
            <button className="icon-btn" title={`${full.full ? t('issue.exitFull') : t('issue.full')} (F)`} aria-label={t('issue.full')} aria-pressed={full.full} onClick={full.toggle}>
              {full.full ? <IconMinimize /> : <IconMaximize />}
            </button>
          )}
          {more.length > 0 && (
            <Picker className="icon-btn" ariaLabel={t('issue.more')} align="right" width={250} value="" options={more} onChange={onMore}>
              <IconDots />
            </Picker>
          )}
          {canEdit && <button className="icon-btn danger" title={t('app.delete')} onClick={actions.remove}><IconTrash /></button>}
          <button className="icon-btn" title={`${t('app.close')} (Esc)`} onClick={onClose}><IconX /></button>
        </div>
      </div>

      <div className="panel-scroll">
        <TitleEditor value={issue.title} canEdit={canEdit} onSave={(title) => actions.update({ title })} />
        <QuickProperties issue={issue} data={data} canEdit={canEdit} update={actions.update} />
        <CustomerBanner issue={issue} data={data} />
        {/* On very wide panels (container query in styles.css) the properties become a side rail
            next to the content; otherwise these wrappers are plain blocks and change nothing. */}
        <div className="panel-body">
        <div className="panel-side">
        <PropertyList issue={issue} data={data} canEdit={canEdit} update={actions.update} />
        </div>
        <div className="panel-main">

        <h3 className="panel-h">{t('issue.description')}</h3>
        <DescriptionEditor value={issue.description} canEdit={canEdit} issueKey={issue.key} members={data.members} onSave={(description) => actions.update({ description })} />

        {isEpic(issue, data.issue_types)
          ? <EpicChildren issue={issue} data={data} canEdit={canEdit} />
          : <Subtasks issue={issue} data={data} canEdit={canEdit} onChange={refresh} />}
        <IssueLinks issue={issue} data={data} canEdit={canEdit} />
        <Attachments issue={issue} canEdit={canEdit} onChange={refresh} customerTicket={!!customerOf(issue, data)} />
        <IssueRefs issue={issue} />

        <div className="tabs" role="tablist">
          <button role="tab" aria-selected={tab === 'comments'} className={tab === 'comments' ? 'on' : ''} onClick={() => setTab('comments')}>
            {t('issue.comments')} {issue.comments.length > 0 && <span className="count">{issue.comments.length}</span>}
          </button>
          <button role="tab" aria-selected={tab === 'activity'} className={tab === 'activity' ? 'on' : ''} onClick={() => setTab('activity')}>{t('issue.activity')}</button>
        </div>
        {tab === 'comments'
          ? <Comments key={issue.key} issue={issue} members={data.members} canEdit={canEdit} onChange={refresh} customer={customerOf(issue, data)?.name} />
          : <ActivityList activities={issue.activities} />}
        </div>
        </div>
      </div>
    </div>
  )
}
