// PDF export: a dialog with the options, then a print view (a layer on document.body that the
// print stylesheet shows alone, A4 landscape) and the browser's print dialog ("Save as PDF").
// The default is the customer version: timeline over the full width, titles and progress in %,
// no issue keys, assignees or status. "Details" adds the epic list with keys and status.

import { useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import type { IssueType, Version } from '../../api'
import { Select } from '../../components/Picker'
import { TypeIcon } from '../../components/issue/Types'
import { Field, Modal } from '../../components/ui'
import { Brand } from '../theme/Brand'
import { useTheme } from '../theme/api'
import { useMeData, useWindowEvent } from '../../hooks'
import { useLang, useT, type TKey } from '../../i18n'
import { datesOf, percent, releases, sortScheduled, type EpicRow, type ScheduledRow } from './model'
import { EpicStatus, MiniProgress } from './parts'
import {
  addMonths, fullDate, gridLines, labelFits, lastMonthOf, longMonth, midFraction, monthRange, monthsBetween, placement, shortDate, ticks, type Placement, type Range,
} from './scale'

export interface PrintOptions {
  title: string
  /** YYYY-MM, inclusive */
  from: string
  to: string
  progress: boolean
  releases: boolean
  today: boolean
  done: boolean
  /** internal version: epic list with keys and status */
  details: boolean
}

const CHECKS: { key: 'progress' | 'releases' | 'today' | 'done' | 'details'; label: TKey }[] = [
  { key: 'progress', label: 'roadmap.pdf.progress' },
  { key: 'releases', label: 'roadmap.pdf.releases' },
  { key: 'today', label: 'roadmap.pdf.today' },
  { key: 'done', label: 'roadmap.pdf.done' },
  { key: 'details', label: 'roadmap.pdf.details' },
]

/** Options for the PDF: title, period (months) and content. */
export function PdfDialog({ projectName, range, onClose, onCreate }: { projectName: string; range: Range; onClose: () => void; onCreate: (o: PrintOptions) => void }) {
  const t = useT()
  const lang = useLang()
  const [o, setO] = useState<PrintOptions>(() => ({
    title: t('roadmap.pdf.defaultTitle', { p: projectName }),
    from: range.from.slice(0, 7),
    to: lastMonthOf(range),
    progress: true,
    releases: true,
    today: true,
    done: false,
    details: false,
  }))
  const months = useMemo(() => {
    const out: { value: string; label: string }[] = []
    for (let m = addMonths(range.from, -12); m < addMonths(range.to, 24); m = addMonths(m, 1)) out.push({ value: m.slice(0, 7), label: longMonth(m, lang) })
    return out
  }, [range, lang])
  const submit = (e: React.FormEvent) => {
    e.preventDefault()
    onCreate({ ...o, title: o.title.trim() || t('roadmap.pdf.defaultTitle', { p: projectName }) })
  }
  return (
    <Modal title={t('roadmap.pdf.title')} onClose={onClose} width={520}>
      <form className="rm-pdf-form" onSubmit={submit}>
        <Field label={t('roadmap.pdf.docTitle')}>
          <input className="input" value={o.title} onChange={(e) => setO({ ...o, title: e.target.value })} />
        </Field>
        <div className="rm-pdf-range">
          <Field label={t('roadmap.pdf.from')}>
            <Select ariaLabel={t('roadmap.pdf.from')} value={o.from} options={months} onChange={(from) => setO({ ...o, from, to: from > o.to ? from : o.to })} searchable={false} />
          </Field>
          <Field label={t('roadmap.pdf.to')}>
            <Select ariaLabel={t('roadmap.pdf.to')} value={o.to} options={months} onChange={(to) => setO({ ...o, to, from: to < o.from ? to : o.from })} searchable={false} />
          </Field>
        </div>
        <fieldset className="rm-pdf-checks">
          <legend className="field-label">{t('roadmap.pdf.content')}</legend>
          {CHECKS.map((c) => (
            <label key={c.key} className="check">
              <input type="checkbox" checked={o[c.key]} onChange={(e) => setO({ ...o, [c.key]: e.target.checked })} />
              {t(c.label)}
            </label>
          ))}
        </fieldset>
        <p className="muted small">{t('roadmap.pdf.hint')}</p>
        <div className="row-end">
          <button type="button" className="btn btn-ghost" onClick={onClose}>{t('app.cancel')}</button>
          <button className="btn btn-primary">{t('roadmap.pdf.create')}</button>
        </div>
      </form>
    </Modal>
  )
}

/** Nominal content width of an A4 landscape page (px at 96 dpi), used to decide label placement. */
const PAGE_W = 1030
const SIDE_W = 250

interface PrintRow {
  r: ScheduledRow
  p: Placement
}

/** The print layer: a preview on screen, the only thing on paper. Opens the print dialog once shown. */
export function PrintView({ opts, rows, versions, epicType, today, onClose }: {
  opts: PrintOptions
  rows: EpicRow[]
  versions: Version[]
  epicType: IssueType
  today: string
  onClose: () => void
}) {
  const t = useT()
  const lang = useLang()
  const me = useMeData()
  const theme = useTheme()
  const appName = theme.data?.app_name ?? me.app_name
  const range = monthRange(opts.from, opts.to)
  const zoom = monthsBetween(opts.from, opts.to) > 15 ? 'quarters' : 'months'
  const list: PrintRow[] = sortScheduled(opts.done ? rows : rows.filter((r) => !r.done))
    .map((r) => ({ r, p: placement(datesOf(r).start, r.target, range) }))
    .filter((x): x is PrintRow => x.p !== null)
  const rels = opts.releases ? releases(versions).filter((v) => { const a = midFraction(v.release_date, range); return a >= 0 && a <= 1 }) : []
  const lines = gridLines(range, 'months')
  const todayAt = midFraction(today, range)
  const showToday = opts.today && todayAt >= 0 && todayAt <= 1
  const timeW = opts.details ? PAGE_W - SIDE_W : PAGE_W
  const pct = (f: number) => `${f * 100}%`
  const printBtn = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    // focus into the layer (aria-modal): keyboard users must not tab through the page behind it
    printBtn.current?.focus({ preventScroll: true })
    document.body.classList.add('rm-printing')
    const id = window.setTimeout(() => window.print(), 300)
    return () => {
      window.clearTimeout(id)
      document.body.classList.remove('rm-printing')
    }
  }, [])
  useWindowEvent('keydown', (e) => {
    if (e.key === 'Escape' && !e.defaultPrevented) {
      e.preventDefault() // closes only the preview, not an issue panel behind it
      onClose()
    }
  })

  const progressText = (r: ScheduledRow) => (opts.details ? `${r.progress.done}/${r.progress.total}` : `${percent(r.progress)} %`)

  const track = (x: PrintRow, last: boolean) => {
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
      const label = `${r.done ? '✓ ' : ''}${r.epic.title} ${prog}`
      const inside = labelFits(label, (p.right - p.left) * timeW)
      const flip = !inside && p.right > 0.75
      const end = inside ? shortDate(r.target, lang) : <><b>{r.epic.title}</b>{prog && ` ${prog}`} · {shortDate(r.target, lang)}</>
      mark = (
        <>
          <span className={`rmp-bar ${r.done ? 'done' : ''} ${p.clipStart ? 'clip-l' : ''} ${p.clipEnd ? 'clip-r' : ''}`} style={{ left: pct(p.left), width: pct(p.right - p.left) }}>
            {opts.progress && <span className="fill" style={{ width: pct(r.progress.ratio) }} />}
            <span className="lbl">{inside ? <>{r.done && '✓ '}{r.epic.title}{prog && <span>{prog}</span>}</> : null}</span>
          </span>
          <span className={`rmp-end ${flip ? 'flip' : ''}`} style={flip ? { right: `calc(${pct(1 - p.left)} + 8px)` } : { left: `calc(${pct(p.right)} + 8px)` }}>{end}</span>
        </>
      )
    }
    return (
      <div className="rmp-track">
        {lines.map((f) => <i key={f} className="rmp-vline" style={{ left: pct(f) }} />)}
        {rels.map((v) => <i key={v.id} className={`rmp-relline ${v.released ? 'released' : ''}`} style={{ left: pct(midFraction(v.release_date, range)) }} />)}
        {showToday && <i className="rmp-today" style={{ left: pct(todayAt) }}>{last && <span>{t('roadmap.todayAt', { d: shortDate(today, lang) })}</span>}</i>}
        {mark}
      </div>
    )
  }

  const legend = [
    opts.progress ? t('roadmap.pdf.legendBar') : t('roadmap.pdf.legendBarPlain'),
    `◆ ${t('roadmap.pdf.legendMilestone')}`,
    opts.releases && t('roadmap.pdf.legendRelease'),
    showToday && t('roadmap.pdf.legendToday'),
  ].filter(Boolean)

  return createPortal(
    <div className="rm-print" role="dialog" aria-modal aria-label={opts.title}>
      <style>{'@page { size: A4 landscape; margin: 10mm 12mm; }'}</style>
      <div className="rmp-toolbar">
        <span>{t('roadmap.pdf.preview')}</span>
        <button ref={printBtn} type="button" className="btn btn-sm btn-primary" onClick={() => window.print()}>{t('roadmap.pdf.print')}</button>
        <button type="button" className="btn btn-sm" onClick={onClose}>{t('app.close')}</button>
      </div>
      <div className={`rmp-sheet lc-${epicType.color} ${opts.details ? 'details' : 'client'}`}>
        <header className="rmp-head">
          <div>
            <h1>{opts.title}</h1>
            <div className="sub">
              {t('roadmap.pdf.asOf', { d: fullDate(today, lang) })} · {t('roadmap.pdf.range', { a: longMonth(opts.from <= opts.to ? opts.from : opts.to, lang), b: longMonth(opts.from <= opts.to ? opts.to : opts.from, lang) })}
            </div>
          </div>
          <Brand size={22} name={appName} className="brand-lockup rmp-brand" />
        </header>
        {list.length === 0 ? (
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
              {list.map((x, i) => (
                <tr key={x.r.epic.id} className={`rmp-row ${x.r.done ? 'done' : ''}`}>
                  {opts.details && (
                    <td className="rmp-side">
                      <div className="l1"><TypeIcon type={epicType} /><span className="issue-key">{x.r.epic.key}</span><span className="t">{x.r.epic.title}</span></div>
                      <div className="l2"><EpicStatus row={x.r} />{opts.progress && <MiniProgress row={x.r} />}</div>
                    </td>
                  )}
                  <td className="rmp-cell">{track(x, i === list.length - 1)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        <footer className="rmp-foot">{legend.join('  ·  ')}</footer>
      </div>
    </div>,
    document.body,
  )
}
