// Roadmap page (/p/KEY/roadmap): the project's epics on a timeline (desktop) or as a list grouped
// by month (mobile), the "no target date" tray, release flags and the PDF export.

import { useMemo, useRef, useState } from 'react'
import { Link, useLocation, useNavigate, useParams, useSearchParams } from 'react-router'
import { Picker } from '../../components/Picker'
import { useCreateIssueDialog } from '../../components/issue/useCreateIssueShortcut'
import { nextPanelState } from '../../components/layout/panelHistory'
import { Empty, EmptyState, IconChevronDown, IconDownload, IconPlus, ListSkeleton } from '../../components/ui'
import { useIssues, useProject, useProjectEvents } from '../../hooks'
import { errorText, useT } from '../../i18n'
import { epicType as findEpicType } from '../../lib/epics'
import { canEditRole, canManageRole } from '../../lib/roles'
import { useMobileLayout, useRoadmapActions, useZoom } from './hooks'
import { applyRoadmapFilter, datesOf, defaultFilter, epicRows, sortScheduled, unscheduled, type RoadmapFilter } from './model'
import { LazyCreateIssueModal } from '../../components/issue/LazyCreateIssueModal'
import { RoadmapList } from './RoadmapList'
import { IconRoadmap } from './parts'
import { PdfDialog, PrintView, type PrintOptions } from './Pdf'
import { Timeline } from './Timeline'
import { defaultRange, todayIso, ZOOMS } from './scale'
import './roadmap.css'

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
  const [, setParams] = useSearchParams()
  const project = useProject(projectKey)
  const issues = useIssues(projectKey)
  const actions = useRoadmapActions(projectKey)
  const mobile = useMobileLayout()
  const [zoom, setZoom] = useZoom()
  const [filter, setFilter] = useState<RoadmapFilter>(defaultFilter)
  const [todayTick, setTodayTick] = useState(0)
  const [pdfOpen, setPdfOpen] = useState(false)
  const [printing, setPrinting] = useState<PrintOptions | null>(null)
  // focus goes back to "Export PDF" when the dialog or the print preview closes
  const exportBtn = useRef<HTMLButtonElement>(null)
  const backToExport = () => exportBtn.current?.focus({ preventScroll: true })
  const data = project.data
  const et = data ? findEpicType(data.issue_types) : undefined
  const canEdit = !!data && canEditRole(data.project.role)
  const [creating, setCreating] = useCreateIssueDialog(canEdit && !!et)
  const today = todayIso()

  useProjectEvents(projectKey, () => navigate('/'))

  const rows = useMemo(() => (data && issues.data ? epicRows(issues.data, data.issue_types, data.lanes, data.versions) : []), [data, issues.data])
  const filtered = useMemo(() => applyRoadmapFilter(rows, filter), [rows, filter])
  const scheduled = useMemo(() => sortScheduled(filtered), [filtered])
  const tray = useMemo(() => unscheduled(filtered), [filtered])

  if (project.isError) return <div className="page"><Empty>{errorText(t, project.error)}</Empty></div>
  if (issues.isError) return <div className="page"><Empty>{errorText(t, issues.error)}</Empty></div>
  if (!data || !issues.data) return <ListSkeleton />

  const open = (issueKey: string) => setParams({ issue: issueKey }, { state: nextPanelState(location.state) })
  const noDates = filtered.length > 0

  const versionLabel = filter.version === 'all' ? `${t('roadmap.version')}: ${t('roadmap.version.all')}`
    : filter.version === 'none' ? t('roadmap.version.none')
      : data.versions.find((v) => String(v.id) === filter.version)?.name ?? t('roadmap.version')

  let body
  if (!et) {
    const owner = canManageRole(data.project.role)
    body = (
      <EmptyState
        icon={<IconRoadmap />}
        title={t('roadmap.noEpicType')}
        hint={owner ? t('roadmap.noEpicTypeHint') : t('roadmap.noEpicTypeAsk')}
        action={owner && <Link className="btn" to={`/p/${projectKey}/settings?tab=types`}>{t('roadmap.toTypes')}</Link>}
      />
    )
  } else if (rows.length === 0) {
    body = (
      <EmptyState
        icon={<IconRoadmap />}
        title={t('roadmap.noEpics')}
        hint={t('roadmap.noEpicsHint')}
        action={canEdit && <button className="btn btn-primary" onClick={() => setCreating(true)}><IconPlus /> {t('roadmap.newEpic')}</button>}
      />
    )
  } else {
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
          <Picker
            className={`pill ${filter.status !== defaultFilter.status ? 'active' : ''}`}
            ariaLabel={t('roadmap.status')}
            value={filter.status}
            onChange={(v) => setFilter({ ...filter, status: v === 'open' ? 'open' : 'all' })}
            options={[{ value: 'all', label: t('roadmap.status.all') }, { value: 'open', label: t('roadmap.status.open') }]}
          >
            <span className="label">{t('roadmap.status')}: {filter.status === 'open' ? t('roadmap.status.open') : t('roadmap.status.all')}</span>
            <span className="caret"><IconChevronDown /></span>
          </Picker>
          {data.versions.length > 0 && (
            <Picker
              className={`pill ${filter.version !== 'all' ? 'active' : ''}`}
              ariaLabel={t('roadmap.version')}
              value={filter.version}
              searchable={data.versions.length > 8}
              onChange={(v) => setFilter({ ...filter, version: v })}
              options={[
                { value: 'all', label: t('roadmap.version.all') },
                { value: 'none', label: t('roadmap.version.none') },
                ...data.versions.map((v) => ({ value: String(v.id), label: v.name, dim: v.released })),
              ]}
            >
              <span className="label">{versionLabel}</span>
              <span className="caret"><IconChevronDown /></span>
            </Picker>
          )}
          {!mobile && (
            <div className="rm-legend" aria-hidden>
              <span><i className={`lg-bar lc-${et.color}`} />{t('roadmap.legend.bar')}</span>
              <span><i className={`lg-dia lc-${et.color}`} />{t('roadmap.legend.milestone')}</span>
              <span><i className="lg-rel" />{t('roadmap.legend.release')}</span>
              <span><i className="lg-today" />{t('roadmap.legend.today')}</span>
            </div>
          )}
        </div>
        {mobile ? (
          <RoadmapList rows={filtered} epicType={et} emptyText={t('roadmap.noMatch')} onOpen={open} />
        ) : (
          <Timeline
            rows={scheduled}
            tray={tray}
            versions={data.versions}
            members={data.members}
            epicType={et}
            zoom={zoom}
            today={today}
            todayTick={todayTick}
            canEdit={canEdit}
            emptyText={noDates ? <><b>{t('roadmap.noDates')}</b>{canEdit && <span> {t('roadmap.noDatesHint')}</span>}</> : t('roadmap.noMatch')}
            onOpen={open}
            actions={actions}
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
            <button ref={exportBtn} className="btn" onClick={() => setPdfOpen(true)} title={t('roadmap.exportPdf')}><IconDownload /> <span className="btn-label">{t('roadmap.exportPdf')}</span></button>
          )}
          {et && canEdit && (
            <button className="btn btn-primary" onClick={() => setCreating(true)} title={`${t('roadmap.newEpic')} (C)`}><IconPlus /> <span className="btn-label">{t('roadmap.newEpic')}</span> <kbd>C</kbd></button>
          )}
        </div>
      </header>

      {body}

      {pdfOpen && (
        <PdfDialog
          projectName={data.project.name}
          range={defaultRange(sortScheduled(rows).map(datesOf), today)}
          onClose={() => { setPdfOpen(false); backToExport() }}
          onCreate={(o) => { setPdfOpen(false); setPrinting(o) }}
        />
      )}
      {printing && et && <PrintView opts={printing} rows={rows} versions={data.versions} epicType={et} today={today} onClose={() => { setPrinting(null); backToExport() }} />}
      {creating && et && data && <LazyCreateIssueModal data={data} defaults={{ type_id: et.id }} onClose={() => setCreating(false)} onCreated={(i) => open(i.key)} />}
    </div>
  )
}
