// The desktop roadmap: epic list on the left, timeline on the right (months, release flags,
// gridlines, today line, one bar or milestone per epic) and the "no target date" tray below.
// Editors drag bars, edges, milestones, release flags and tray chips (pointer events, mouse and touch).

import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import type { IssueType, Member, Version } from '../../api'
import { DatePicker } from '../../components/DatePicker'
import { TypeIcon } from '../../components/issue/Types'
import { Field, IconEyeOff, Modal } from '../../components/ui'
import { useWindowEvent } from '../../hooks'
import { useLang, useT } from '../../i18n'
import { memberName } from '../../lib/format'
import { isCoarsePointer } from '../../lib/viewport'
import type { useRoadmapActions } from './hooks'
import { datesOf, releases, type EpicRow, type ScheduledRow } from './model'
import { EpicStatus, MiniProgress } from './parts'
import {
  addDays, applyDrag, dateAt, dayDelta, defaultRange, dragPatch, fullDate, gridLines, isMajorLine, labelFit, midFraction, period, placement,
  shortDate, snapRange, ticks, timelineWidth, type DragMode, type EpicDates, type Range, type Zoom,
} from './scale'

/** Row and header heights (px); the left column and the timeline must agree. */
const ROW_H = 54
const MONTHS_H = 32
const REL_H = 34
const HEAD_H = MONTHS_H + REL_H

type Drag =
  | { kind: 'epic'; key: string; mode: DragMode; x0: number; delta: number; moved: boolean }
  | { kind: 'release'; id: number; orig: string; x0: number; delta: number; moved: boolean }
  // a tray chip: an epic (key) or a release without date (version)
  | { kind: 'chip'; key: string; version?: number; title: string; x0: number; y0: number; x: number; y: number; date: string | null; moved: boolean }

interface Props {
  /** epics on the timeline (filtered, sorted) */
  rows: ScheduledRow[]
  /** epics without a target date */
  tray: EpicRow[]
  /** versions whose release flags are shown */
  versions: Version[]
  /** unreleased versions without a release date (tray; dragged onto the timeline they get one) */
  undated: Version[]
  /** gives a release from the tray its date */
  onDateRelease: (id: number, date: string) => void
  members: Member[]
  epicType: IssueType
  zoom: Zoom
  /** the chosen period, shown as it is (null: automatic, around the epics, in whole units of the zoom) */
  fixedRange: Range | null
  today: string
  /** incremented by the "Today" button: scroll to today */
  todayTick: number
  /** shows the epics' progress (bar fill, "x of y", tooltip) */
  progress: boolean
  canEdit: boolean
  /** shown instead of rows when there are none */
  emptyText: ReactNode
  /** shown in the left column when there are no rows (instead of emptyText on the timeline) */
  emptySide?: ReactNode
  onOpen: (key: string) => void
  /** hides an epic from the view (and the PDF) */
  onHide: (key: string) => void
  actions: ReturnType<typeof useRoadmapActions>
  /** creates a release from the release row */
  onAddRelease: (name: string, date: string) => Promise<boolean>
}

export function Timeline({ rows, tray, versions, undated, onDateRelease, members, epicType, zoom, fixedRange, today, todayTick, progress, canEdit, emptyText, emptySide, onOpen, onHide, actions, onAddRelease }: Props) {
  const t = useT()
  const lang = useLang()
  const scrollRef = useRef<HTMLDivElement>(null)
  const timeRef = useRef<HTMLDivElement>(null)
  const gridRef = useRef<HTMLDivElement>(null)
  const containerW = useWidth(scrollRef)
  // a chosen period is shown exactly (the epics are filtered by it); else whole units of the zoom,
  // around the epics, or around the releases while there are none
  const range = useMemo(() => {
    if (fixedRange) return fixedRange
    const dates = rows.length ? rows.map(datesOf) : versions.flatMap((v) => (v.release_date ? [{ start: null, target: v.release_date }] : []))
    return snapRange(defaultRange(dates, today), zoom)
  }, [fixedRange, rows, versions, today, zoom])
  const width = timelineWidth(range, zoom, containerW)
  const px = (f: number) => f * width
  const rels = useMemo(() => releases(versions), [versions])
  const [drag, setDrag] = useState<Drag | null>(null)
  const dragRef = useRef<Drag | null>(null)
  const suppressClick = useRef(false)
  const [hover, setHover] = useState<string | null>(null)
  const canDrag = canEdit && !isCoarsePointer()
  const [pop, setPop] = useState<string | null>(null)
  // a release from the tray whose date is set in a dialog (click instead of drag: keyboard, touch)
  const [dating, setDating] = useState<Version | null>(null)
  // The visible part of the timeline (px), so tooltips and popovers open inside it.
  const [view, setView] = useState({ l: 0, r: 0 })
  const updateView = () => {
    const el = scrollRef.current
    if (el) setView({ l: el.scrollLeft, r: el.scrollLeft + el.clientWidth })
  }
  const vis = view.r > view.l ? view : { l: 0, r: width }

  // Scroll today into view (on load, zoom change and the "Today" button).
  const measured = containerW > 0
  useLayoutEffect(() => {
    const el = scrollRef.current
    if (!el || !measured) return
    // Today sits a month after the start of the default range; scroll only when it would be out of view.
    const x = midFraction(today, range) * width
    el.scrollLeft = todayTick === 0 && x >= 0 && x < el.clientWidth * 0.8 ? 0 : Math.max(0, x - el.clientWidth / 4)
    updateView()
    // Only on these triggers, not on every data change (that would undo the user's scrolling).
  }, [zoom, todayTick, measured, fixedRange?.from, fixedRange?.to])
  useEffect(updateView, [containerW])

  /** The day under the pointer when it is over the timeline (tray chips), else null. */
  const dropDate = (x: number, y: number): string | null => {
    const s = scrollRef.current?.getBoundingClientRect()
    const g = gridRef.current?.getBoundingClientRect()
    const tm = timeRef.current?.getBoundingClientRect()
    if (!s || !g || !tm || x < s.left || x > s.right || y < g.top || y > g.bottom) return null
    return dateAt((x - tm.left) / width, range)
  }

  const commit = (d: Drag) => {
    if (d.kind === 'epic') {
      const row = rows.find((r) => r.epic.key === d.key)
      if (!row) return
      const before = datesOf(row)
      const body = dragPatch(before, applyDrag(d.mode, before, d.delta))
      if (!body) return
      // A stored start hidden because it lies after the target (e.g. a target taken from a moved
      // release) would make the server refuse a new target before it: the epic becomes a milestone.
      const start = row.epic.start_date
      if (body.target_date && !('start_date' in body) && start && start > body.target_date) body.start_date = null
      void actions.patchEpic(d.key, body)
    } else if (d.kind === 'release') {
      if (d.delta !== 0) void actions.moveRelease(d.id, addDays(d.orig, d.delta))
    } else if (d.date && d.version !== undefined) {
      onDateRelease(d.version, d.date)
    } else if (d.date) {
      const epic = tray.find((r) => r.epic.key === d.key)?.epic
      // A start after the new target would be rejected: the epic becomes a milestone then.
      const clearStart = !!epic?.start_date && epic.start_date > d.date
      void actions.patchEpic(d.key, clearStart ? { target_date: d.date, start_date: null } : { target_date: d.date })
    }
  }

  const dragging = drag !== null
  useEffect(() => {
    if (!dragging) return
    const set = (d: Drag | null) => { dragRef.current = d; setDrag(d) }
    const move = (e: PointerEvent) => {
      const d = dragRef.current
      if (!d) return
      const dx = e.clientX - d.x0
      if (d.kind === 'chip') set({ ...d, x: e.clientX, y: e.clientY, moved: d.moved || Math.hypot(dx, e.clientY - d.y0) > 4, date: dropDate(e.clientX, e.clientY) })
      else {
        // A few pixels of jitter during a click are no drag (zoomed out, 3 px are several days).
        const moved = d.moved || Math.abs(dx) > 3
        set({ ...d, moved, delta: moved ? dayDelta(dx, width, range) : 0 })
      }
    }
    const up = () => {
      const d = dragRef.current
      set(null)
      if (!d?.moved) return
      // the click that follows this pointerup must not open the epic
      suppressClick.current = true
      window.setTimeout(() => { suppressClick.current = false }, 0)
      commit(d)
    }
    const cancel = () => set(null)
    const esc = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      e.preventDefault()
      const d = dragRef.current
      cancel()
      // The button is still held: the click after releasing it must not open the epic (or the
      // release popover) either.
      if (d?.moved) suppressClickUntilRelease()
    }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', up)
    window.addEventListener('pointercancel', cancel)
    window.addEventListener('keydown', esc, true)
    return () => {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', up)
      window.removeEventListener('pointercancel', cancel)
      window.removeEventListener('keydown', esc, true)
    }
    // commit/dropDate read this render's data; the listeners are renewed when it changes.
  }, [dragging, width, range, rows, tray, actions, onDateRelease])

  const startDrag = (e: React.PointerEvent, d: Drag) => {
    // No dragging with touch: a finger swiping across the timeline must scroll it, not move epics.
    if (!canDrag || e.button !== 0) return
    e.preventDefault()
    e.stopPropagation()
    setHover(null)
    setPop(null)
    dragRef.current = d
    setDrag(d)
  }
  const click = (key: string) => {
    if (!suppressClick.current) onOpen(key)
  }

  // Grab-to-pan: dragging an empty spot of the timeline with the mouse scrolls it sideways (touch
  // scrolls natively). Bars, milestones and flags that can be dragged stop the event in startDrag.
  const [panning, setPanning] = useState(false)
  const startPan = (e: React.PointerEvent<HTMLDivElement>) => {
    const el = scrollRef.current
    if (!el || e.pointerType !== 'mouse' || e.button !== 0 || dragRef.current) return
    const x0 = e.clientX
    const left0 = el.scrollLeft
    let moved = false
    const move = (ev: PointerEvent) => {
      const dx = ev.clientX - x0
      if (!moved && Math.abs(dx) <= 3) return
      if (!moved) {
        moved = true
        setPanning(true)
        setHover(null)
        setPop(null)
      }
      el.scrollLeft = left0 - dx
    }
    const end = () => {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', end)
      window.removeEventListener('pointercancel', end)
      if (!moved) return
      setPanning(false)
      // the click that follows must not open an epic or the release popover
      suppressClick.current = true
      window.setTimeout(() => { suppressClick.current = false }, 0)
    }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', end)
    window.addEventListener('pointercancel', end)
  }
  /** Ignores clicks until the pointer is released (the click right after the release included). */
  const suppressClickUntilRelease = () => {
    suppressClick.current = true
    const release = () => {
      window.removeEventListener('pointerup', release, true)
      window.removeEventListener('pointerdown', release, true)
      window.setTimeout(() => { suppressClick.current = false }, 0)
    }
    window.addEventListener('pointerup', release, true)
    // a pointerup outside the window may be lost: the next press ends it then
    window.addEventListener('pointerdown', release, true)
  }

  // the end of a bar: its target date, or "open" when none is planned
  const endText = (d: EpicDates) => (d.open ? t('roadmap.openEnd') : shortDate(d.target, lang))
  const shown = (r: ScheduledRow): EpicDates => (drag?.kind === 'epic' && drag.key === r.epic.key ? applyDrag(drag.mode, datesOf(r), drag.delta) : datesOf(r))
  const releaseDate = (v: Version & { release_date: string }) => (drag?.kind === 'release' && drag.id === v.id ? addDays(drag.orig, drag.delta) : v.release_date)

  const openRelease = (e: React.MouseEvent<HTMLDivElement>) => {
    if (!canEdit || suppressClick.current || e.target !== e.currentTarget) return
    const tm = timeRef.current?.getBoundingClientRect()
    if (!tm) return
    setPop(dateAt((e.clientX - tm.left) / width, range))
  }

  const tickList = ticks(range, zoom, lang)
  const lines = gridLines(range, zoom)
  const todayAt = midFraction(today, range)
  const showToday = todayAt >= 0 && todayAt <= 1
  const draggedEpic = drag?.kind === 'epic' && drag.moved ? rows.find((r) => r.epic.key === drag.key) : undefined
  const hovered = !drag && hover ? rows.findIndex((r) => r.epic.key === hover) : -1
  const origin = useOrigin(timeRef, hovered >= 0 || pop !== null)
  const ghostDate = pop ?? (drag?.kind === 'chip' ? drag.date : null)
  const bodyH = Math.max(rows.length, 1) * ROW_H

  return (
    <>
      <div className={`rm lc-${epicType.color} ${drag?.moved || panning ? 'is-dragging' : ''}`} ref={gridRef}>
        <div className="rm-side">
          <div className="rm-side-head" style={{ height: HEAD_H }}>{t('roadmap.epics')} <span>· {rows.length}</span></div>
          {rows.map((r) => (
            <div key={r.epic.id} className="rm-srow-wrap" style={{ height: ROW_H }}>
              <button type="button" className={`rm-srow ${r.done ? 'done' : ''}`} onClick={() => onOpen(r.epic.key)}>
                <span className="l1"><TypeIcon type={epicType} /><span className="issue-key">{r.epic.key}</span><span className="t">{r.epic.title}</span></span>
                <span className="l2"><EpicStatus row={r} />{progress && <MiniProgress row={r} />}</span>
              </button>
              <button type="button" className="rm-hide" title={t('roadmap.hide')} aria-label={t('roadmap.hideEpic', { t: r.epic.title })} onClick={() => onHide(r.epic.key)}>
                <IconEyeOff />
              </button>
            </div>
          ))}
          {rows.length === 0 && <div className="rm-side-empty" style={{ height: ROW_H }}>{emptySide}</div>}
        </div>

        <div className="rm-scroll" ref={scrollRef} onScroll={updateView} onPointerDown={startPan}>
          <div className="rm-time" ref={timeRef} style={{ width }}>
            <div className="rm-head">
              <div className="rm-months" style={{ height: MONTHS_H }}>
                {tickList.map((x) => (
                  <div key={x.iso} className="rm-mlabel" style={{ left: px(x.left), width: px(x.width) }}>
                    {x.label}{x.year && <span> {x.year}</span>}
                  </div>
                ))}
              </div>
              <div className={`rm-rel ${canEdit ? 'editable' : ''}`} style={{ height: REL_H }} onClick={openRelease}>
                {rels.map((v) => {
                  const d = releaseDate(v)
                  const at = midFraction(d, range)
                  if (at < 0 || at > 1) return null
                  return (
                    <span
                      key={v.id}
                      className={`rm-flag ${v.released ? 'released' : ''} ${canEdit ? 'draggable' : ''} ${drag?.kind === 'release' && drag.id === v.id ? 'dragging' : ''}`}
                      style={{ left: px(at) }}
                      title={`${v.name} · ${fullDate(d, lang)}`}
                      onPointerDown={(e) => startDrag(e, { kind: 'release', id: v.id, orig: v.release_date, x0: e.clientX, delta: 0, moved: false })}
                    >
                      ◆ {v.name} <small>{shortDate(d, lang)}</small>
                    </span>
                  )
                })}
                {canEdit && <span className="rm-rel-hint">{t('roadmap.releaseHint')}</span>}
              </div>
            </div>

            <div className="rm-lines" style={{ top: HEAD_H }} aria-hidden>
              {lines.map((f) => <div key={f} className={`rm-vline ${isMajorLine(dateAt(f + 0.0001, range), zoom) ? 'major' : ''}`} style={{ left: px(f) }} />)}
              {rels.map((v) => {
                const at = midFraction(releaseDate(v), range)
                return at >= 0 && at <= 1 ? <div key={v.id} className={`rm-relline ${v.released ? 'released' : ''}`} style={{ left: px(at) }} /> : null
              })}
            </div>
            {showToday && (
              <div className="rm-today" style={{ left: px(todayAt) }} title={fullDate(today, lang)}>
                <span>{t('roadmap.today')}</span>
              </div>
            )}
            {ghostDate && <div className="rm-ghostline" style={{ left: px(midFraction(ghostDate, range)), top: MONTHS_H }} aria-hidden />}

            <div className="rm-body" style={{ height: bodyH }}>
              {rows.length === 0 && <div className="rm-empty-row" style={{ height: ROW_H }}>{!emptySide && emptyText}</div>}
              {rows.map((r) => {
                const d = shown(r)
                const p = placement(d.start, d.target, range)
                const { done, total } = r.progress
                const count = progress ? `${done}/${total}` : ''
                const handlers = {
                  onClick: () => click(r.epic.key),
                  onPointerEnter: (e: React.PointerEvent) => { if (e.pointerType === 'mouse') setHover(r.epic.key) },
                  onPointerLeave: () => setHover(null),
                  onFocus: () => setHover(r.epic.key),
                  onBlur: () => setHover(null),
                }
                const aria = `${r.epic.title}, ${period(d, lang)}`
                if (!p) return <div key={r.epic.id} className="rm-row" style={{ height: ROW_H }} />
                if (p.kind === 'milestone') {
                  return (
                    <div key={r.epic.id} className={`rm-row ${r.done ? 'done' : ''}`} style={{ height: ROW_H }}>
                      <button
                        type="button"
                        className={`rm-dia ${canEdit ? 'draggable' : ''}`}
                        style={{ left: px(p.at) }}
                        aria-label={aria}
                        data-epic={r.epic.key}
                        {...handlers}
                        onPointerDown={(e) => startDrag(e, { kind: 'epic', key: r.epic.key, mode: 'milestone', x0: e.clientX, delta: 0, moved: false })}
                      />
                      <span className="rm-dlabel" style={{ left: px(p.at) + 14 }}>
                        {r.epic.title}<span>{shortDate(d.target, lang)}{count && ` · ${count}`}</span>
                      </span>
                    </div>
                  )
                }
                const left = px(p.left)
                const w = Math.max(6, px(p.right) - left)
                const fit = labelFit(r.done ? '✓ ' : '', r.epic.title, count, w)
                return (
                  <div key={r.epic.id} className={`rm-row ${r.done ? 'done' : ''}`} style={{ height: ROW_H }}>
                    <button
                      type="button"
                      className={`rm-bar ${r.done ? 'done' : ''} ${d.open ? 'open-end' : ''} ${p.clipStart ? 'clip-l' : ''} ${p.clipEnd ? 'clip-r' : ''} ${canEdit && !r.noTarget ? 'draggable' : ''}`}
                      style={{ left, width: w }}
                      aria-label={aria}
                      data-epic={r.epic.key}
                      {...handlers}
                      // an epic without target moves by its edges only (moving it would invent a target)
                      onPointerDown={r.noTarget ? undefined : (e) => startDrag(e, { kind: 'epic', key: r.epic.key, mode: 'move', x0: e.clientX, delta: 0, moved: false })}
                    >
                      {progress && <span className="fill" style={{ width: `${r.progress.ratio * 100}%` }} />}
                      <span className="lbl">
                        {fit === 'full' ? <>{r.done && '✓ '}{r.epic.title}{count && <span>{count}</span>}</> : fit === 'short' ? <>{r.done && '✓ '}{r.epic.title}</> : r.done && w >= 24 ? '✓' : null}
                      </span>
                      {canDrag && !p.clipStart && (
                        <span className="rm-handle start" title={t('roadmap.dragStart')} onPointerDown={(e) => startDrag(e, { kind: 'epic', key: r.epic.key, mode: 'start', x0: e.clientX, delta: 0, moved: false })} />
                      )}
                      {canDrag && !p.clipEnd && (
                        <span className="rm-handle end" title={d.open ? t('roadmap.dragSetTarget') : t('roadmap.dragEnd')} onPointerDown={(e) => startDrag(e, { kind: 'epic', key: r.epic.key, mode: 'end', x0: e.clientX, delta: 0, moved: false })} />
                      )}
                    </button>
                    <span className="rm-end" style={{ left: left + w + 8 }}>
                      {fit === 'full' ? endText(d) : fit === 'short' ? <>{count && `${count} · `}{endText(d)}</> : <><b>{r.epic.title}</b> {count} · {endText(d)}</>}
                    </span>
                  </div>
                )
              })}
            </div>

            {draggedEpic && <DragLabel row={draggedEpic} dates={shown(draggedEpic)} index={rows.indexOf(draggedEpic)} range={range} width={width} />}
            {hovered >= 0 && origin && (
              <Tooltip row={rows[hovered]!} index={hovered} members={members} progress={progress} canEdit={canEdit} epicType={epicType} x={tipX(rows[hovered]!, range, width)} view={vis} origin={origin} />
            )}
            {pop && origin && <ReleasePopover date={pop} x={px(midFraction(pop, range))} view={vis} origin={origin} onClose={() => setPop(null)} onCreate={onAddRelease} />}
          </div>
        </div>
      </div>

      {(tray.length > 0 || undated.length > 0) && (
        <div className={`rm-tray lc-${epicType.color}`}>
          {tray.length > 0 && (
            <div className="rm-tray-group">
              <h4>{t('roadmap.trayEpics')} · {tray.length}</h4>
              {tray.map((r) => (
                <button
                  key={r.epic.id}
                  type="button"
                  className={`rm-chip ${canEdit ? 'draggable' : ''} ${drag?.kind === 'chip' && drag.key === r.epic.key && drag.moved ? 'dragging' : ''}`}
                  onClick={() => click(r.epic.key)}
                  onPointerDown={(e) => startDrag(e, { kind: 'chip', key: r.epic.key, title: r.epic.title, x0: e.clientX, y0: e.clientY, x: e.clientX, y: e.clientY, date: null, moved: false })}
                >
                  <TypeIcon type={epicType} /><span className="issue-key">{r.epic.key}</span>{r.epic.title}
                </button>
              ))}
              {canDrag && <span className="muted">{t('roadmap.trayHint')}</span>}
            </div>
          )}
          {undated.length > 0 && (
            <div className="rm-tray-group">
              <h4>{t('roadmap.undatedReleases')} · {undated.length}</h4>
              {undated.map((v) => canEdit ? (
                <button
                  key={v.id}
                  type="button"
                  className={`rm-chip rm-rchip ${canDrag ? 'draggable' : ''} ${drag?.kind === 'chip' && drag.version === v.id && drag.moved ? 'dragging' : ''}`}
                  onClick={() => { if (!suppressClick.current) setDating(v) }}
                  onPointerDown={(e) => startDrag(e, { kind: 'chip', key: `v${v.id}`, version: v.id, title: `◆ ${v.name}`, x0: e.clientX, y0: e.clientY, x: e.clientX, y: e.clientY, date: null, moved: false })}
                >
                  <i aria-hidden>◆</i>{v.name}
                </button>
              ) : (
                <span key={v.id} className="rm-chip rm-rchip"><i aria-hidden>◆</i>{v.name}</span>
              ))}
              {canDrag && <span className="muted">{t('roadmap.trayHint')}</span>}
            </div>
          )}
        </div>
      )}
      {dating && <ReleaseDateModal version={dating} today={today} onClose={() => setDating(null)} onSave={(d) => { onDateRelease(dating.id, d); setDating(null) }} />}
      {drag?.kind === 'chip' && drag.moved && (
        <div className="rm-chip-ghost" style={{ left: drag.x + 12, top: drag.y + 12 }} aria-hidden>
          {drag.title}{drag.date && <span>{fullDate(drag.date, lang)}</span>}
        </div>
      )}
    </>
  )
}

/** Where the tooltip of a row is anchored (px). */
function tipX(r: ScheduledRow, range: ReturnType<typeof snapRange>, width: number): number {
  const p = placement(datesOf(r).start, r.target, range)
  if (!p) return 0
  return (p.kind === 'bar' ? p.left : p.at) * width
}

/** Dates next to the bar while it is dragged. */
function DragLabel({ row, dates, index, range, width }: { row: ScheduledRow; dates: EpicDates; index: number; range: ReturnType<typeof snapRange>; width: number }) {
  const lang = useLang()
  const p = placement(dates.start, dates.target, range)
  const x = p ? (p.kind === 'bar' ? p.left : p.at) * width : 0
  return (
    <div className="rm-draglabel" style={{ left: Math.max(4, Math.min(x, width - 220)), top: HEAD_H + index * ROW_H - 4 }} role="status" aria-label={row.epic.title}>
      {period(dates, lang)}
    </div>
  )
}

/** Rough height of the tooltip (px), to decide whether it fits below its row. */
const TIP_H = 200

function Tooltip({ row, index, members, progress, canEdit, epicType, x, view, origin }: {
  row: ScheduledRow
  /** viewport position of the timeline's top-left corner (the tooltip is portalled to the body) */
  origin: { x: number; y: number }
  index: number
  members: Member[]
  progress: boolean
  canEdit: boolean
  epicType: IssueType
  x: number
  view: { l: number; r: number }
}) {
  const t = useT()
  const lang = useLang()
  const { done, total } = row.progress
  const v = row.version
  // Below the row unless that runs off the bottom of the window (and there is room above).
  const rowTop = origin.y + HEAD_H + index * ROW_H
  const below = rowTop + ROW_H + TIP_H <= window.innerHeight || rowTop - TIP_H < 0
  const top = HEAD_H + index * ROW_H + (below ? ROW_H - 6 : 6)
  const assignee = memberName(members, row.epic.assignee_id)
  const dates = datesOf(row)
  return createPortal(
    <div className={`rm-tip ${below ? '' : 'above'}`} style={{ left: origin.x + Math.max(view.l + 4, Math.min(x, view.r - 324)), top: origin.y + top }} role="tooltip" id="rm-tip">
      <h5><TypeIcon type={epicType} />{row.epic.title}</h5>
      <dl>
        <dt>{dates.start ? t('roadmap.tip.period') : t('roadmap.tip.target')}</dt>
        <dd>{period(dates, lang)}{row.targetFromVersion && v && <span className="muted"> ({t('roadmap.tip.fromVersion', { v: v.name })})</span>}</dd>
        {v && <><dt>{t('roadmap.tip.version')}</dt><dd>{v.name}{v.release_date && ` (${fullDate(v.release_date, lang)})`}</dd></>}
        {progress && <>
          <dt>{t('roadmap.tip.progress')}</dt>
          <dd>{total > 0 ? t('roadmap.tip.progressValue', { d: done, n: total }) : t('roadmap.tip.noIssues')}</dd>
        </>}
        <dt>{t('roadmap.tip.status')}</dt>
        <dd>{[row.lane?.name, assignee].filter(Boolean).join(' · ')}</dd>
      </dl>
      <div className="foot">{!canEdit ? t('roadmap.tip.hintRead') : row.noTarget ? t('roadmap.tip.hintOpen') : t('roadmap.tip.hint')}</div>
    </div>,
    document.body,
  )
}

/** Viewport position of an element's top-left corner, kept current while scrolling/resizing. */
function useOrigin(ref: React.RefObject<HTMLElement | null>, active: boolean): { x: number; y: number } | null {
  const [o, setO] = useState<{ x: number; y: number } | null>(null)
  useLayoutEffect(() => {
    const el = ref.current
    if (!active || !el) return setO(null)
    const update = () => {
      const r = el.getBoundingClientRect()
      setO({ x: r.left, y: r.top })
    }
    update()
    window.addEventListener('scroll', update, true)
    window.addEventListener('resize', update)
    return () => {
      window.removeEventListener('scroll', update, true)
      window.removeEventListener('resize', update)
    }
  }, [ref, active])
  return o
}

/** "New release" popover at a date of the release row. */
/** Sets the release date of a version from the tray (the way without dragging). */
function ReleaseDateModal({ version, today, onClose, onSave }: { version: Version; today: string; onClose: () => void; onSave: (date: string) => void }) {
  const t = useT()
  const [day, setDay] = useState(today)
  return (
    <Modal title={t('roadmap.undatedTitle', { name: version.name })} onClose={onClose} width={380}>
      <form className="stack" onSubmit={(e) => { e.preventDefault(); if (day) onSave(day) }}>
        <Field label={t('roadmap.releaseDate')}>
          <DatePicker className="full" value={day} ariaLabel={t('roadmap.releaseDate')} onChange={setDay} />
        </Field>
        <div className="row-end">
          <button type="button" className="btn" onClick={onClose}>{t('app.cancel')}</button>
          <button className="btn btn-primary" disabled={!day}>{t('app.save')}</button>
        </div>
      </form>
    </Modal>
  )
}

function ReleasePopover({ date, x, view, origin, onClose, onCreate }: {
  date: string
  /** viewport position of the timeline's top-left corner (the popover is portalled to the body) */
  origin: { x: number; y: number }
  x: number
  view: { l: number; r: number }
  onClose: () => void
  onCreate: (name: string, date: string) => Promise<boolean>
}) {
  const t = useT()
  const ref = useRef<HTMLFormElement>(null)
  const nameRef = useRef<HTMLInputElement>(null)
  // no autoFocus: it would scroll the timeline
  useEffect(() => nameRef.current?.focus({ preventScroll: true }), [])
  const [name, setName] = useState('')
  const [day, setDay] = useState(date)
  const [busy, setBusy] = useState(false)
  useEffect(() => setDay(date), [date])
  useWindowEvent('pointerdown', (e) => {
    // the release date's calendar opens outside the popover (portal)
    if (ref.current && !ref.current.contains(e.target as Node) && !(e.target as Element).closest?.('.datepicker')) onClose()
  })
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!name.trim() || !day || busy) return
    setBusy(true)
    const ok = await onCreate(name.trim(), day)
    setBusy(false)
    if (ok) onClose()
  }
  const left = x + 280 > view.r ? Math.max(view.l + 4, x - 274) : x + 14
  return createPortal(
    <form
      ref={ref}
      className="rm-pop"
      style={{ left: origin.x + left, top: origin.y + MONTHS_H + REL_H - 4 }}
      onSubmit={submit}
      onKeyDown={(e) => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); onClose() } }}
      aria-label={t('roadmap.newRelease')}
    >
      <h5>{t('roadmap.newRelease')}</h5>
      <label className="field">
        <span className="field-label">{t('roadmap.releaseName')}</span>
        <input ref={nameRef} className="input input-sm" value={name} onChange={(e) => setName(e.target.value)} placeholder="1.2" />
      </label>
      <div className="field">
        <span className="field-label">{t('roadmap.releaseDate')}</span>
        <DatePicker className="as-input as-input-sm" clearable={false} ariaLabel={t('roadmap.releaseDate')} value={day} onChange={setDay} />
      </div>
      <div className="row-end">
        <button type="button" className="btn btn-sm btn-ghost" onClick={onClose}>{t('app.cancel')}</button>
        <button className="btn btn-sm btn-primary" disabled={!name.trim() || !day || busy}>{t('app.create')}</button>
      </div>
    </form>,
    document.body,
  )
}

/** Client width of an element, kept up to date. */
function useWidth(ref: RefObject<HTMLElement | null>): number {
  const [w, setW] = useState(0)
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    setW(el.clientWidth)
    if (typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(() => setW(el.clientWidth))
    ro.observe(el)
    return () => ro.disconnect()
  }, [ref])
  return w
}
