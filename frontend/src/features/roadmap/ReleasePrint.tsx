// The "Releases" layout of the PDF (see releases.ts): a time axis with the releases as events and
// a card per release listing its epics, alternating above and below the axis; epics without a
// release date in a last card past the end of the axis. Positions are fractions of the sheet's width,
// so the preview and the printed page (narrower) look the same.

import { useLayoutEffect, useRef } from 'react'
import type { Label } from '../../api'
import { useLang, useT, type TKey } from '../../i18n'
import type { EpicRow } from './model'
import { cardWidth, dotColor, spreadCards, type ReleasePlan, type ReleaseState } from './releases'
import { fullDate, gridLines, longMonth, midFraction, printZoom, shortDate, ticks, type Range } from './scale'

/** Height of the band with the axis (px) and the axis' place in it. */
const BAND = 78
const AXIS = 48
const GAP = 0.018
/** Where the axis starts and ends (fractions), and where the marker of the card without release sits. */
const START = 0.015
const END_WITH_REST = 0.85
const END = 0.985
const REST_AT = 0.94
/** Epics listed per card; more are counted ("+3 more"), so a card fits on the page. */
const MAX_LIST = 8
/** Height (px) the cards and the axis may take on an A4 landscape page below the heading; taller is scaled down. */
const FIT_H = 520
const MIN_SCALE = 0.6

const BADGE: Record<ReleaseState, TKey> = {
  released: 'roadmap.pdf.released',
  next: 'roadmap.pdf.nextRelease',
  planned: 'roadmap.pdf.planned',
}

interface Item {
  key: string
  /** marker position (fraction of the width) */
  x: number
  state: ReleaseState | 'none'
  title: string
  when: string
  rows: EpicRow[]
}

export function ReleaseLayout({ plan, range, labels, today, showToday, details }: {
  plan: ReleasePlan
  range: Range
  labels: Label[]
  today: string
  showToday: boolean
  details: boolean
}) {
  const t = useT()
  const lang = useLang()
  // one page: the layout as tall as it naturally is, scaled down to what is left of the page
  const box = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    const el = box.current
    if (!el) return
    el.style.zoom = ''
    const h = el.getBoundingClientRect().height
    if (h > FIT_H) el.style.zoom = String(Math.max(MIN_SCALE, FIT_H / h))
  })
  const end = plan.undated.length > 0 ? END_WITH_REST : END
  const x = (f: number) => START + f * (end - START)
  const pct = (f: number) => `${f * 100}%`

  const items: Item[] = plan.groups.map((g) => ({
    key: String(g.version.id),
    x: x(g.at),
    state: g.state,
    title: g.version.name,
    // a release that is out has its day; a planned one only its month (plans move)
    when: g.state === 'released' ? fullDate(g.version.release_date, lang) : longMonth(g.version.release_date, lang),
    rows: g.rows,
  }))
  if (plan.undated.length > 0) items.push({ key: 'none', x: REST_AT, state: 'none', title: t('roadmap.pdf.noRelease'), when: '', rows: plan.undated })
  if (items.length === 0) return <p className="rmp-empty">{t('roadmap.pdf.noReleases')}</p>

  // alternately above and below the axis, each side spread so its cards don't overlap
  const sides = [items.filter((_, i) => i % 2 === 0), items.filter((_, i) => i % 2 === 1)]
  const w = cardWidth(Math.max(sides[0]!.length, sides[1]!.length), GAP)
  const lefts = sides.map((side) => spreadCards(side.map((it) => it.x), w, GAP))
  const centre = new Map(sides.flatMap((side, s) => side.map((it, i) => [it.key, lefts[s]![i]! + w / 2] as const)))

  const zoom = printZoom(range)
  const todayAt = midFraction(today, range)
  const todayShown = showToday && todayAt >= 0 && todayAt <= 1
  const dots = new Map(items.flatMap((it) => it.rows).map((r) => [r.epic.id, dotColor(r, labels)]))
  const used = labels.filter((l) => [...dots.values()].some((d) => d?.id === l.id))

  const card = (it: Item, i: number, side: number) => {
    const left = lefts[side]![i]!
    const prevRight = i === 0 ? 0 : lefts[side]![i - 1]! + w
    return (
      <div key={it.key} className={`rmr-card ${it.state}`} style={{ width: pct(w), marginLeft: pct(left - prevRight) }}>
        <div className="rmr-head"><b>{it.title}</b>{it.when && <span>{it.when}</span>}</div>
        {it.state !== 'none' && <span className={`rmr-badge ${it.state}`}>{it.state === 'released' && '✓ '}{t(BADGE[it.state])}</span>}
        <ul>
          {it.rows.slice(0, MAX_LIST).map((r) => {
            const l = dots.get(r.epic.id)
            // in a release that is out, done is what the badge says already
            const done = r.done && it.state !== 'released'
            return (
              <li key={r.epic.id} className={done ? 'done' : ''}>
                <i className={l ? `lc-${l.color}` : 'none'} />
                <span>{details && <span className="issue-key">{r.epic.key}</span>}{done && '✓ '}{r.epic.title}</span>
              </li>
            )
          })}
          {it.rows.length > MAX_LIST && <li className="more">{t('roadmap.pdf.more', { n: it.rows.length - MAX_LIST })}</li>}
        </ul>
      </div>
    )
  }

  // connectors: from the card's edge to its marker on the axis (viewBox: 1000 wide, stretched); the
  // slant above the axis stays above the month labels
  const lines = sides.flatMap((side, s) => side.map((it) => {
    const cx = centre.get(it.key)! * 1000
    const mx = it.x * 1000
    const d = s === 0
      ? `M${cx} 0 L${mx} ${AXIS - 30} L${mx} ${AXIS}`
      : `M${mx} ${AXIS} L${mx} ${AXIS + 12} L${cx} ${BAND - 6} L${cx} ${BAND}`
    return <path key={it.key} d={d} />
  }))

  return (
    <>
      <div className="rmr" ref={box}>
        <div className="rmr-row up">{sides[0]!.map((it, i) => card(it, i, 0))}</div>
        <div className="rmr-band" style={{ height: BAND }}>
          <svg className="rmr-lines" viewBox={`0 0 1000 ${BAND}`} preserveAspectRatio="none" aria-hidden>
            <line className="axis" x1={START * 1000 - 8} y1={AXIS} x2={end * 1000} y2={AXIS} />
            {plan.undated.length > 0 && <line className="axis rest" x1={end * 1000} y1={AXIS} x2={995} y2={AXIS} />}
            {[0, ...gridLines(range, zoom === 'months' ? 'months' : 'year')].map((f) => (
              <line key={f} className="tick" x1={x(f) * 1000} y1={AXIS - 5} x2={x(f) * 1000} y2={AXIS + 5} />
            ))}
            {lines}
          </svg>
          {/* in the middle of its month (quarter, year): a release on the 30th sits inside its month */}
          {ticks(range, zoom, lang).map((k) => (
            <span key={k.iso} className="rmr-month" style={{ left: pct(x(k.left + k.width / 2)), top: AXIS - 26 }}>{k.label}{k.year && ` ${k.year}`}</span>
          ))}
          {todayShown && (
            <span className="rmr-today" style={{ left: pct(x(todayAt)), top: AXIS - 14 }}>
              <span>{t('roadmap.todayAt', { d: shortDate(today, lang) })}</span>
            </span>
          )}
          {items.map((it) => <i key={it.key} className={`rmr-marker ${it.state}`} style={{ left: pct(it.x), top: AXIS }} />)}
        </div>
        <div className="rmr-row down">{sides[1]!.map((it, i) => card(it, i, 1))}</div>
      </div>
      {used.length > 0 && (
        <footer className="rmp-foot rmr-legend">
          {used.map((l) => <span key={l.id}><i className={`lc-${l.color}`} />{l.name}</span>)}
        </footer>
      )}
    </>
  )
}
