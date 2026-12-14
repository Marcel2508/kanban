// Roadmap page (/p/KEY/roadmap): the project's epics on a timeline (desktop) or as a list grouped
// by month (mobile), the "no target date" tray, release flags and the PDF export. Filters, period,
// hidden epics and the PDF's options live in the URL (view.ts): a link reopens the same view.

import { useMemo, useRef, useState } from 'react'
import type { IssueType } from '../../api'
import { Link, useLocation, useNavigate, useParams, useSearchParams } from 'react-router'
import { useCreateIssueDialog } from '../../components/issue/useCreateIssueShortcut'
import { nextPanelState, pageChangedState } from '../../components/layout/panelHistory'
import { Empty, EmptyState, IconDownload, IconLink, IconPencil, IconPlus, ListSkeleton, toast } from '../../components/ui'
import { useIssues, useMobileLayout, useProject, useProjectEvents, useWindowEvent } from '../../hooks'
import { errorText, useT } from '../../i18n'
import { copyText } from '../../lib/clipboard'
import { isTypingEvent, overlayOpen } from '../../lib/keyboard'
import { epicType as findEpicType } from '../../lib/epics'
import { canEditRole, canManageRole } from '../../lib/roles'
import { useRoadmapActions, useZoom } from './hooks'
import { datesOf, epicRows, isScheduled, releases, sortScheduled, unscheduled } from './model'
import { LazyCreateIssueModal } from '../../components/issue/LazyCreateIssueModal'
import { RoadmapFilters } from './Filters'
import { RoadmapList } from './RoadmapList'
import { IconRoadmap } from './parts'
import { PrintView } from './Pdf'
import { Timeline } from './Timeline'
import { placement, todayIso, ZOOMS } from './scale'
import { defaultView, effectiveView, filterRows, isChanged, parseView, periodRange, printRange, releaseChoices, releaseRange, splitHidden, undatedReleases, writeView, type RoadmapView } from './view'
import './roadmap.css'

/** Stands in for the epic type on a timeline without epics (only its colour is used). */
const NO_EPIC_TYPE: IssueType = { id: 0, project_id: 0, name: '', icon: 'epic', color: 'purple', position: 0, is_default: false, is_epic: true }

/** Remount per project so local state never leaks across projects. */
export default function RoadmapRoute() {
  const { key = '' } = useParams()
  return <Roadmap key={key.toUpperCase()} />
}

function Roadmap() {
  const { key = '' } = useParams()
  const projectKey = key.toUpperCase()
  const t = useT()
  const navigate = useNavigate()
  const location = useLocation()
  const [params, setParams] = useSearchParams()
  const project = useProject(projectKey)
  const issues = useIssues(projectKey)
  const actions = useRoadmapActions(projectKey)
  const mobile = useMobileLayout()
  const [zoom, setZoom] = useZoom()
  const urlView = useMemo(() => parseView(params), [params])
  // Replaces the history entry: filters are no steps "back" goes through. Under an open panel, its
  // close must not go back past the change (pageChangedState).
  const setView = (v: RoadmapView) => setParams(writeView(params, v), { replace: true, state: pageChangedState(location.state) })
  const [todayTick, setTodayTick] = useState(0)
  const [printing, setPrinting] = useState(false)
  // focus goes back to "Export PDF" when the print preview closes
  const exportBtn = useRef<HTMLButtonElement>(null)
  const backToExport = () => exportBtn.current?.focus({ preventScroll: true })
  const data = project.data
  const et = data ? findEpicType(data.issue_types) : undefined
  const canEdit = !!data && canEditRole(data.project.role)
  // the timeline changes dates with a drag or a click: only after "Edit" (E) was switched on, never
  // remembered, so a visit can't move anything by accident
  const [editing, setEditing] = useState(false)
  const editable = canEdit && editing
  useWindowEvent('keydown', (e) => {
    if (!canEdit || mobile || e.key !== 'e' || e.metaKey || e.ctrlKey || e.altKey || e.defaultPrevented || isTypingEvent(e) || overlayOpen()) return
    e.preventDefault()
    setEditing((x) => !x)
  })
  const [creating, setCreating] = useCreateIssueDialog(canEdit && !!et)
  const today = todayIso()

  useProjectEvents(projectKey, () => navigate('/'))

  // labels and versions deleted since the link was made filter nothing
  const view = useMemo(() => (data ? effectiveView(urlView, data.labels, data.versions) : urlView), [urlView, data])
  const rows = useMemo(() => (data && issues.data ? epicRows(issues.data, data.issue_types, data.lanes, data.versions) : []), [data, issues.data])
  const period = useMemo(() => periodRange(view.period, today), [view.period, today])
  const { filtered, shown, hidden } = useMemo(() => {
    const s = splitHidden(filterRows(rows, view), view)
    // with a chosen period only the epics that reach into it (the tray stays: its epics have no date)
    return { filtered: s.shown, hidden: s.hidden, shown: period ? s.shown.filter((r) => !isScheduled(r) || placement(datesOf(r).start, r.target, period)) : s.shown }
  }, [rows, view, period])
  const scheduled = useMemo(() => sortScheduled(shown), [shown])
  const tray = useMemo(() => unscheduled(shown), [shown])
  const flagChoices = useMemo(() => releaseChoices(data?.versions ?? [], shown, view, hidden.length), [data, shown, view, hidden.length])
  const flags = useMemo(() => flagChoices.filter((c) => c.shown).map((c) => c.version), [flagChoices])
  const undated = useMemo(() => undatedReleases(data?.versions ?? [], shown, view, hidden.length), [data, shown, view, hidden.length])

  if (project.isError) return <div className="page"><Empty>{errorText(t, project.error)}</Empty></div>
  if (issues.isError) return <div className="page"><Empty>{errorText(t, issues.error)}</Empty></div>
  if (!data || !issues.data) return <ListSkeleton />

  const open = (issueKey: string) => {
    const next = new URLSearchParams(params)
    next.set('issue', issueKey)
    setParams(next, { state: nextPanelState(location.state) })
  }
  const hide = (issueKey: string) => setView({ ...view, hidden: [...urlView.hidden, issueKey] })
  // the PDF's releases layout groups the epics by release: with a period an epic counts for its release
  // in it, whatever its own dates (only epics hidden by hand or by the filters stay out)
  const releasesPdf = view.print.layout === 'releases'
  const printRows = releasesPdf ? filtered : shown
  const printFlags = releasesPdf ? releaseChoices(data.versions, filtered, view, hidden.length).filter((c) => c.shown).map((c) => c.version) : flags
  // "no epic has a date yet" only when that is true, not when the period leaves the dated ones out
  const noDates = filtered.length > 0 && !filtered.some(isScheduled)
  // a release created in a narrowed view would get no flag: show it by hand
  const addRelease = (name: string, date: string) =>
    actions.addRelease(name, date, (v) => {
      if (!releaseChoices([...(data?.versions ?? []), v], shown, view, hidden.length).find((c) => c.version.id === v.id)?.shown) {
        setView({ ...view, showReleases: [...view.showReleases, v.id] })
      }
    })
  // a release dragged out of the tray: in a narrowed view its new flag is shown by hand (else it would vanish)
  const dateRelease = (id: number, date: string) => {
    const v = data.versions.find((x) => x.id === id)
    if (v && !releaseChoices([{ ...v, release_date: date }], shown, view, hidden.length)[0]?.shown) {
      setView({ ...view, showReleases: [...view.showReleases, id], hideReleases: view.hideReleases.filter((x) => x !== id) })
    }
    void actions.moveRelease(id, date)
  }
  const copyLink = async () => {
    const link = new URLSearchParams(params)
    link.delete('issue')
    const q = link.toString()
    const ok = await copyText(`${window.location.origin}/p/${projectKey}/roadmap${q ? `?${q}` : ''}`)
    toast(ok ? t('app.copied') : t('app.copyManual'), ok ? undefined : 'err')
  }
  const changed = isChanged(urlView)

  const owner = canManageRole(data.project.role)
  const toTypes = owner && <Link className="btn btn-sm" to={`/p/${projectKey}/settings?tab=types`}>{t('roadmap.toTypes')}</Link>
  const newEpic = canEdit && et && <button className="btn btn-primary" onClick={() => setCreating(true)}><IconPlus /> {t('roadmap.newEpic')}</button>
  let body
  if (rows.length === 0 && (mobile || (releases(data.versions).length === 0 && undated.length === 0))) {
    body = !et ? (
      <EmptyState icon={<IconRoadmap />} title={t('roadmap.noEpicType')} hint={owner ? t('roadmap.noEpicTypeHint') : t('roadmap.noEpicTypeAsk')} action={toTypes} />
    ) : (
      <EmptyState icon={<IconRoadmap />} title={t('roadmap.noEpics')} hint={t('roadmap.noEpicsHint')} action={newEpic} />
    )
  } else if (rows.length === 0) {
    // no epics yet, but releases: the timeline with its release flags (new ones by a click in their row)
    body = (
      <>
        <div className="filter-bar rm-toolbar">
          <div className="rm-seg" role="group" aria-label={t('roadmap.zoom')}>
            {ZOOMS.map((z) => (
              <button key={z} type="button" className={zoom === z ? 'on' : ''} aria-pressed={zoom === z} onClick={() => setZoom(z)}>{t(`roadmap.zoom.${z}`)}</button>
            ))}
          </div>
          <button type="button" className="btn btn-sm" onClick={() => setTodayTick((n) => n + 1)}>{t('roadmap.today')}</button>
        </div>
        <Timeline
          rows={[]}
          tray={[]}
          versions={flags}
          undated={undated}
          onDateRelease={dateRelease}
          members={data.members}
          epicType={et ?? NO_EPIC_TYPE}
          zoom={zoom}
          fixedRange={period}
          today={today}
          todayTick={todayTick}
          progress={view.progress}
          canEdit={editable}
          emptyText={null}
          emptySide={<><b>{t(et ? 'roadmap.noEpics' : 'roadmap.noEpicType')}</b>{et ? canEdit && <span><button className="btn btn-sm btn-primary" onClick={() => setCreating(true)}><IconPlus /> {t('roadmap.newEpic')}</button></span> : toTypes && <span>{toTypes}</span>}</>}
          onOpen={open}
          onHide={hide}
          actions={actions}
          onAddRelease={addRelease}
        />
      </>
    )
  } else if (et) {
    body = (
      <>
        <div className="filter-bar rm-toolbar">
          {!mobile && (
            <>
              <div className="rm-seg" role="group" aria-label={t('roadmap.zoom')}>
                {ZOOMS.map((z) => (
                  <button key={z} type="button" className={zoom === z ? 'on' : ''} aria-pressed={zoom === z} onClick={() => setZoom(z)}>{t(`roadmap.zoom.${z}`)}</button>
                ))}
              </div>
              <button type="button" className="btn btn-sm" onClick={() => setTodayTick((n) => n + 1)}>{t('roadmap.today')}</button>
            </>
          )}
          <RoadmapFilters view={view} onChange={setView} labels={data.labels} versions={data.versions} releases={flagChoices} hidden={hidden} today={today} />
          {changed && (
            <button type="button" className="btn btn-sm btn-ghost" onClick={() => setView({ ...defaultView, progress: view.progress, print: view.print })}>{t('roadmap.reset')}</button>
          )}
          {!mobile && (
            <div className="rm-legend" aria-hidden>
              <span><i className={`lg-bar lc-${et.color}`} />{view.progress ? t('roadmap.legend.bar') : t('roadmap.legend.barPlain')}</span>
              <span><i className={`lg-dia lc-${et.color}`} />{t('roadmap.legend.milestone')}</span>
              <span><i className="lg-rel" />{t('roadmap.legend.release')}</span>
              <span><i className="lg-today" />{t('roadmap.legend.today')}</span>
            </div>
          )}
        </div>
        {mobile ? (
          <RoadmapList rows={shown} epicType={et} progress={view.progress} emptyText={t('roadmap.noMatch')} onOpen={open} />
        ) : (
          <Timeline
            rows={scheduled}
            tray={tray}
            versions={flags}
            undated={undated}
            onDateRelease={dateRelease}
            members={data.members}
            epicType={et}
            zoom={zoom}
            fixedRange={period}
            today={today}
            todayTick={todayTick}
            progress={view.progress}
            canEdit={editable}
            emptyText={noDates ? <><b>{t('roadmap.noDates')}</b>{canEdit && <span> {t('roadmap.noDatesHint')}</span>}</> : t('roadmap.noMatch')}
            onOpen={open}
            onHide={hide}
            actions={actions}
            onAddRelease={addRelease}
          />
        )}
      </>
    )
  }

  return (
    <div className="page page-roadmap">
      <header className="page-head">
        <div>
          <div className="crumb">{data.project.name}</div>
          <h1>{t('roadmap.title')}</h1>
        </div>
        <div className="head-actions">
          {!canEdit && <span className="badge">{t('app.readonly')}</span>}
          {et && rows.length > 0 && (
            <>
              <button className="btn rm-copy" onClick={() => void copyLink()} title={t('roadmap.copyLinkHint')} aria-label={t('roadmap.copyLink')}><IconLink /> <span className="btn-label">{t('roadmap.copyLink')}</span></button>
              <button ref={exportBtn} className="btn" onClick={() => setPrinting(true)} title={t('roadmap.exportPdf')}><IconDownload /> <span className="btn-label">{t('roadmap.exportPdf')}</span></button>
            </>
          )}
          {/* the phone list has nothing to drag */}
          {canEdit && !mobile && (
            <button className={`btn rm-edit ${editing ? 'on' : ''}`} aria-pressed={editing} aria-label={t('roadmap.edit')} title={`${t('roadmap.edit')} (E)`} onClick={() => setEditing((x) => !x)}>
              <IconPencil /> <span className="btn-label">{t('roadmap.edit')}</span> <kbd>E</kbd>
            </button>
          )}
          {et && canEdit && (
            <button className="btn btn-primary" onClick={() => setCreating(true)} title={`${t('roadmap.newEpic')} (C)`}><IconPlus /> <span className="btn-label">{t('roadmap.newEpic')}</span> <kbd>C</kbd></button>
          )}
        </div>
      </header>

      {body}

      {printing && et && (
        <PrintView
          opts={{ ...view.print, progress: view.progress }}
          defaultTitle={t('roadmap.pdf.defaultTitle', { p: data.project.name })}
          rows={printRows}
          versions={printFlags}
          labels={data.labels}
          range={releasesPdf ? releaseRange(view.period, printRows, printFlags, today) : printRange(view.period, printRows, today)}
          epicType={et}
          today={today}
          onChange={({ progress, ...print }) => setView({ ...view, progress, print })}
          onClose={() => { setPrinting(false); backToExport() }}
        />
      )}
      {creating && et && data && <LazyCreateIssueModal data={data} defaults={{ type_id: et.id }} onClose={() => setCreating(false)} onCreated={(i) => open(i.key)} />}
    </div>
  )
}
