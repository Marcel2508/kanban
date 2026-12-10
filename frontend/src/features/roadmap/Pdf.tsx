// PDF export: a print view of what the roadmap shows (filters, period, hidden epics and release
// flags come from the view, see view.ts), a layer on document.body that the print stylesheet shows
// alone (A4 landscape), printed with the browser's print dialog ("Save as PDF"). Its options (title,
// layout, progress — the roadmap's own switch, timeline only —, today line, details) sit in the
// preview's toolbar and are part of the URL too.
// The default is the customer version: timeline over the full width, titles and progress in %,
// no issue keys, assignees or status. "Details" adds the epic list with keys and status.
// Layout "Releases" (ReleasePrint.tsx) shows a time axis with the releases and their epics instead.

import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import type { IssueType, Label, Version } from '../../api'
import { TypeIcon } from '../../components/issue/Types'
import { Brand } from '../theme/Brand'
import { useTheme } from '../theme/api'
import { useMeData, useWindowEvent } from '../../hooks'
import { useLang, useT, type TKey } from '../../i18n'
import { datesOf, percent, releases, sortScheduled, type EpicRow, type ScheduledRow } from './model'
import { EpicStatus, MiniProgress } from './parts'
import {
  fullDate, gridLines, labelFit, lastMonthOf, longMonth, midFraction, placement, printZoom, shortDate, ticks, type Placement, type Range,
} from './scale'
import { ReleaseLayout } from './ReleasePrint'
import { releasePlan } from './releases'
import { MAX_TITLE, type PrintLayout, type PrintOptions } from './view'

/** The print options plus the roadmap's progress switch, which the preview offers too. */
type PdfOptions = PrintOptions & { progress: boolean }

const CHECKS: { key: 'progress' | 'today' | 'details'; label: TKey }[] = [
  { key: 'progress', label: 'roadmap.pdf.progress' },
  { key: 'today', label: 'roadmap.pdf.today' },
  { key: 'details', label: 'roadmap.pdf.details' },
]
const LAYOUTS: { key: PrintLayout; label: TKey }[] = [
  { key: 'timeline', label: 'roadmap.pdf.layoutTimeline' },
  { key: 'releases', label: 'roadmap.pdf.layoutReleases' },
]

/** Nominal content width of an A4 landscape page (px at 96 dpi), used to decide label placement. */
const PAGE_W = 1030
const SIDE_W = 250

interface PrintRow {
  r: ScheduledRow
  p: Placement
}

/**
 * The print layer: a preview on screen with the PDF's own options, the only thing on paper.
 * rows are the epics the roadmap shows, versions those whose release flags it shows, range the
 * period (whole months; for the releases layout, see releaseRange).
 */
export function PrintView({ opts, defaultTitle, rows, versions, labels, range, epicType, today, onChange, onClose }: {
  opts: PdfOptions
  defaultTitle: string
  rows: EpicRow[]
  versions: Version[]
  labels: Label[]
  range: Range
  epicType: IssueType
  today: string
  onChange: (o: PdfOptions) => void
  onClose: () => void
}) {
  const t = useT()
  const lang = useLang()
  const me = useMeData()
  const theme = useTheme()
  const appName = theme.data?.app_name ?? me.app_name
  const title = opts.title ?? defaultTitle
  const releasesLayout = opts.layout === 'releases'
  const lastMonth = lastMonthOf(range)
  const zoom = printZoom(range)
  const list: PrintRow[] = sortScheduled(rows)
    .map((r) => ({ r, p: placement(datesOf(r).start, r.target, range) }))
    .filter((x): x is PrintRow => x.p !== null)
  const rels = releases(versions).filter((v) => { const a = midFraction(v.release_date, range); return a >= 0 && a <= 1 })
  const lines = gridLines(range, 'months')
  const todayAt = midFraction(today, range)
  const showToday = opts.today && todayAt >= 0 && todayAt <= 1
  const timeW = opts.details ? PAGE_W - SIDE_W : PAGE_W
  const pct = (f: number) => `${f * 100}%`
  const printBtn = useRef<HTMLButtonElement>(null)
  // the title is edited here and saved (to the URL) when the field is left; Escape drops the edit
  const [draft, setDraft] = useState(title)
  useEffect(() => setDraft(title), [title])
  const discard = useRef(false)
  const saveTitle = () => {
    const v = draft.trim()
    if (discard.current) {
      discard.current = false
      setDraft(title)
      return
    }
    const next = v && v !== defaultTitle ? v : null
    if (next !== opts.title) onChange({ ...opts, title: next })
  }
  // printing with the browser's shortcut while the field is focused takes the typed title too
  useWindowEvent('beforeprint', () => {
    if (document.activeElement?.classList.contains('rmp-title-input')) (document.activeElement as HTMLInputElement).blur()
  })

  useEffect(() => {
    // focus into the layer (aria-modal): keyboard users must not tab through the page behind it
    printBtn.current?.focus({ preventScroll: true })
    document.body.classList.add('rm-printing')
    return () => document.body.classList.remove('rm-printing')
  }, [])
  useWindowEvent('keydown', (e) => {
    if (e.key === 'Escape' && !e.defaultPrevented) {
      e.preventDefault() // closes only the preview, not an issue panel behind it
      onClose()
    }
  })

  const progressText = (r: ScheduledRow) => (opts.details ? `${r.progress.done}/${r.progress.total}` : `${percent(r.progress)} %`)

  const track = (x: PrintRow) => {
    const { r, p } = x
    const prog = opts.progress ? progressText(r) : ''
    let mark
    if (p.kind === 'milestone') {
      const flip = p.at > 0.8
      mark = (
        <>
          <span className="rmp-dia" style={{ left: pct(p.at) }} />
          <span className={`rmp-dlabel ${flip ? 'flip' : ''}`} style={flip ? { right: `calc(${pct(1 - p.at)} + 14px)` } : { left: `calc(${pct(p.at)} + 14px)` }}>
            {r.epic.title}<span>{shortDate(r.target, lang)}{opts.details && opts.progress ? ` · ${prog}` : ''}</span>
          </span>
        </>
      )
    } else {
      const fit = labelFit(r.done ? '✓ ' : '', r.epic.title, prog, (p.right - p.left) * timeW)
      const flip = fit !== 'full' && p.right > 0.75
      const open = datesOf(r).open
      const endText = open ? t('roadmap.openEnd') : shortDate(r.target, lang)
      const end = fit === 'full' ? endText : fit === 'short' ? <>{prog && `${prog} · `}{endText}</> : <><b>{r.epic.title}</b>{prog && ` ${prog}`} · {endText}</>
      mark = (
        <>
          <span className={`rmp-bar ${r.done ? 'done' : ''} ${open ? 'open-end' : ''} ${p.clipStart ? 'clip-l' : ''} ${p.clipEnd ? 'clip-r' : ''}`} style={{ left: pct(p.left), width: pct(p.right - p.left) }}>
            {opts.progress && <span className="fill" style={{ width: pct(r.progress.ratio) }} />}
            <span className="lbl">{fit === 'full' ? <>{r.done && '✓ '}{r.epic.title}{prog && <span>{prog}</span>}</> : fit === 'short' ? <>{r.done && '✓ '}{r.epic.title}</> : null}</span>
          </span>
          <span className={`rmp-end ${flip ? 'flip' : ''}`} style={flip ? { right: `calc(${pct(1 - p.left)} + 8px)` } : { left: `calc(${pct(p.right)} + 8px)` }}>{end}</span>
        </>
      )
    }
    return (
      <div className="rmp-track">
        {lines.map((f) => <i key={f} className="rmp-vline" style={{ left: pct(f) }} />)}
        {rels.map((v) => <i key={v.id} className={`rmp-relline ${v.released ? 'released' : ''}`} style={{ left: pct(midFraction(v.release_date, range)) }} />)}
        {showToday && <i className="rmp-today" style={{ left: pct(todayAt) }} />}
        {mark}
      </div>
    )
  }

  const legend = [
    opts.progress ? t('roadmap.pdf.legendBar') : t('roadmap.pdf.legendBarPlain'),
    `◆ ${t('roadmap.pdf.legendMilestone')}`,
    list.some((x) => datesOf(x.r).open) && t('roadmap.pdf.legendOpen'),
    rels.length > 0 && t('roadmap.pdf.legendRelease'),
    showToday && t('roadmap.pdf.legendToday'),
  ].filter(Boolean)

  return createPortal(
    <div className="rm-print" role="dialog" aria-modal aria-label={title}>
      <style>{'@page { size: A4 landscape; margin: 10mm 12mm; }'}</style>
      <div className="rmp-toolbar">
        <span className="rmp-tb-name">{t('roadmap.pdf.preview')}</span>
        <label className="rmp-tb-title">
          <span>{t('roadmap.pdf.docTitle')}</span>
          <input
            className="input input-sm rmp-title-input"
            value={draft}
            maxLength={MAX_TITLE}
            onChange={(e) => setDraft(e.target.value)}
            onBlur={saveTitle}
            onKeyDown={(e) => {
              if (e.key !== 'Enter' && e.key !== 'Escape') return
              // Escape only leaves the field (the preview stays open), without the edit
              e.preventDefault()
              discard.current = e.key === 'Escape'
              e.currentTarget.blur()
            }}
          />
        </label>
        <div className="rm-seg" role="group" aria-label={t('roadmap.pdf.layout')}>
          {LAYOUTS.map((l) => (
            <button key={l.key} type="button" className={opts.layout === l.key ? 'on' : ''} aria-pressed={opts.layout === l.key} onClick={() => onChange({ ...opts, layout: l.key })}>
              {t(l.label)}
            </button>
          ))}
        </div>
        {/* the releases layout has no progress */}
        {CHECKS.filter((c) => !(releasesLayout && c.key === 'progress')).map((c) => (
          <label key={c.key} className="rmp-tb-check">
            <input type="checkbox" checked={opts[c.key]} onChange={(e) => onChange({ ...opts, [c.key]: e.target.checked })} />
            {/* the releases layout adds only the keys */}
            {t(releasesLayout && c.key === 'details' ? 'roadmap.pdf.detailsKeys' : c.label)}
          </label>
        ))}
        <span className="rmp-tb-actions">
          <button ref={printBtn} type="button" className="btn btn-sm btn-primary" onClick={() => window.print()}>{t('roadmap.pdf.print')}</button>
          <button type="button" className="btn btn-sm" onClick={onClose}>{t('app.close')}</button>
        </span>
      </div>
      <div className={`rmp-sheet lc-${epicType.color} ${opts.details ? 'details' : 'client'} ${releasesLayout ? 'releases' : ''}`}>
        <header className="rmp-head">
          <div>
            <h1>{title}</h1>
            <div className="sub">
              {t('roadmap.pdf.asOf', { d: fullDate(today, lang) })} · {t('roadmap.pdf.range', { a: longMonth(range.from, lang), b: longMonth(lastMonth, lang) })}
            </div>
          </div>
          <Brand size={22} name={appName} className="brand-lockup rmp-brand" />
        </header>
        {releasesLayout ? (
          <ReleaseLayout plan={releasePlan(rows, versions, range)} range={range} labels={labels} today={today} showToday={opts.today} details={opts.details} />
        ) : list.length === 0 ? (
          <p className="rmp-empty">{t('roadmap.pdf.empty')}</p>
        ) : (
          <table className="rmp-table">
            <colgroup>
              {opts.details && <col style={{ width: SIDE_W }} />}
              <col />
            </colgroup>
            <thead>
              <tr>
                {opts.details && <th className="rmp-side-head">{t('roadmap.epics')} <span>· {list.length}</span></th>}
                <th className="rmp-time-head">
                  <div className="rmp-months">
                    {ticks(range, zoom, lang).map((x) => (
                      <span key={x.iso} style={{ left: pct(x.left), width: pct(x.width) }}>{x.label}{x.year && <small> {x.year}</small>}</span>
                    ))}
                  </div>
                  {/* its own row: on the last epic's row the label covered the text next to open bars */}
                  {showToday && (
                    <div className="rmp-todayrow"><span style={{ left: pct(todayAt) }}>{t('roadmap.todayAt', { d: shortDate(today, lang) })}</span></div>
                  )}
                  {rels.length > 0 && (
                    <div className="rmp-rel">
                      {rels.map((v) => (
                        <span key={v.id} className={`rmp-flag ${v.released ? 'released' : ''}`} style={{ left: pct(midFraction(v.release_date, range)) }}>
                          ◆ {v.name} <small>{shortDate(v.release_date, lang)}</small>
                        </span>
                      ))}
                    </div>
                  )}
                </th>
              </tr>
            </thead>
            <tbody>
              {list.map((x) => (
                <tr key={x.r.epic.id} className={`rmp-row ${x.r.done ? 'done' : ''}`}>
                  {opts.details && (
                    <td className="rmp-side">
                      <div className="l1"><TypeIcon type={epicType} /><span className="issue-key">{x.r.epic.key}</span><span className="t">{x.r.epic.title}</span></div>
                      <div className="l2"><EpicStatus row={x.r} />{opts.progress && <MiniProgress row={x.r} />}</div>
                    </td>
                  )}
                  <td className="rmp-cell">{track(x)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        {!releasesLayout && <footer className="rmp-foot">{legend.join('  ·  ')}</footer>}
      </div>
    </div>,
    document.body,
  )
}
