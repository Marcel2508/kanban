import { DragDropContext, Draggable, Droppable, type DraggableProvided, type DraggableStateSnapshot, type DropResult } from '@hello-pangea/dnd'
import { useCallback, useEffect, useRef, useState, type ReactNode, type RefObject } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { qk, type Issue, type IssueDetail } from '../../api'
import { useMoveIssue } from '../../hooks'
import { errorText, useT } from '../../i18n'
import { neighbours } from '../../lib/ranking'
import { toast } from '../ui'

export type SortableDrop =
  | { kind: 'out'; item: Issue }
  | { kind: 'reorder'; item: Issue; prev: Issue | null; next: Issue | null; order: Issue[] }

/** How far outside the list the pointer must be for "out" (overshooting the first or last place is not). */
export const OUT_MARGIN = 24

/**
 * What a drag in a sortable list did: let go well outside it (out: off the list and the pointer more than
 * OUT_MARGIN beyond its box, `outside`), at another position (reorder: its new neighbours and the new
 * order), or nothing (cancelled, same place, just off the list's edge).
 */
export function sortableDrop(items: Issue[], r: Pick<DropResult, 'reason' | 'draggableId' | 'source' | 'destination'>, outside: boolean): SortableDrop | null {
  if (r.reason !== 'DROP') return null // cancelled (Escape)
  const item = items.find((i) => String(i.id) === r.draggableId)
  if (!item) return null
  if (!r.destination) return outside ? { kind: 'out', item } : null
  if (r.destination.index === r.source.index) return null
  const rest = items.filter((i) => i.id !== item.id)
  const { prev, next } = neighbours(rest, r.destination.index)
  return { kind: 'reorder', item, prev, next, order: [...rest.slice(0, r.destination.index), item, ...rest.slice(r.destination.index)] }
}

interface Props {
  /** droppable id, unique on the page */
  id: string
  items: Issue[]
  canDrag: boolean
  /** the item went to another position; prev/next are its new neighbours */
  onReorder: (item: Issue, prev: Issue | null, next: Issue | null, order: Issue[]) => void
  /** the item was let go outside the list */
  onDragOut: (item: Issue) => void
  row: (item: Issue) => ReactNode
  /** after the rows, inside the list's box (e.g. the "add" input) */
  children?: ReactNode
  className?: string
}

/**
 * An issue list in the panel that can be reordered by dragging (mouse; touch after a long press) and
 * whose rows can be pulled out of it. The dragged row is drawn on document.body (renderClone): the
 * panel is a size container, which would offset the library's fixed positioning.
 */
export function SortableRows({ id, items, canDrag, onReorder, onDragOut, row, children, className }: Props) {
  const list = useRef<HTMLDivElement | null>(null)
  const tracker = useOutsideTracker(list)
  const onDragEnd = (r: DropResult) => {
    const d = sortableDrop(items, r, tracker.isOutside())
    tracker.stop()
    if (d?.kind === 'out') onDragOut(d.item)
    if (d?.kind === 'reorder') onReorder(d.item, d.prev, d.next, d.order)
  }
  const draggable = (item: Issue, p: DraggableProvided, s: DraggableStateSnapshot) => (
    <div
      ref={p.innerRef}
      {...p.draggableProps}
      {...p.dragHandleProps}
      className={`sortable-row ${s.isDragging ? 'dragging' : ''} ${s.isDragging && !s.draggingOver && tracker.out ? 'drag-out' : ''}`}
    >
      {row(item)}
    </div>
  )
  return (
    <DragDropContext onDragStart={tracker.start} onDragEnd={onDragEnd}>
      <Droppable
        droppableId={id}
        isDropDisabled={!canDrag}
        renderClone={(p, s, rubric) => {
          const item = items.find((i) => String(i.id) === rubric.draggableId)
          return item ? draggable(item, p, s) : missingClone(p)
        }}
      >
        {(dp) => (
          <div ref={(el) => { dp.innerRef(el); list.current = el }} {...dp.droppableProps} className={className}>
            {items.map((item, index) => (
              <Draggable key={item.id} draggableId={String(item.id)} index={index} isDragDisabled={!canDrag}>
                {(p, s) => draggable(item, p, s)}
              </Draggable>
            ))}
            {dp.placeholder}
            {children}
          </div>
        )}
      </Droppable>
    </DragDropContext>
  )
}

/**
 * The dragged copy of an item that left the list under a running drag (a live update removed it):
 * renderClone must still return an element for the library, never one built from a missing item.
 */
export const missingClone = (p: DraggableProvided) => <div ref={p.innerRef} {...p.draggableProps} {...p.dragHandleProps} />

/**
 * Whether the pointer (mouse or touch) is more than OUT_MARGIN outside the list during a drag: `out` for
 * the look, `isOutside()` for the drop. start/stop around the drag; listeners never outlive it.
 */
export function useOutsideTracker(list: RefObject<HTMLElement | null>) {
  const outside = useRef(false)
  const [out, setOut] = useState(false)
  const running = useRef<AbortController | null>(null)
  const stop = useCallback(() => {
    running.current?.abort()
    running.current = null
    outside.current = false
    setOut(false)
  }, [])
  const start = useCallback(() => {
    stop()
    const ctl = new AbortController()
    running.current = ctl
    const track = (x: number, y: number) => {
      const b = list.current?.getBoundingClientRect()
      if (!b) return
      const o = x < b.left - OUT_MARGIN || x > b.right + OUT_MARGIN || y < b.top - OUT_MARGIN || y > b.bottom + OUT_MARGIN
      if (o === outside.current) return
      outside.current = o
      setOut(o)
    }
    window.addEventListener('pointermove', (e) => track(e.clientX, e.clientY), { capture: true, signal: ctl.signal })
    window.addEventListener('touchmove', (e) => { const t = e.touches[0]; if (t) track(t.clientX, t.clientY) }, { capture: true, passive: true, signal: ctl.signal })
  }, [list, stop])
  useEffect(() => () => running.current?.abort(), []) // unmounted mid-drag
  return { start, stop, out, isOutside: () => outside.current }
}

/**
 * Reordering an open issue's subtasks or an epic's issues: shows the new order at once, then moves the
 * dragged issue between its new neighbours (the same rank as on the board and in the backlog).
 */
export function usePanelReorder(issue: IssueDetail, field: 'subtasks' | 'children') {
  const t = useT()
  const qc = useQueryClient()
  const move = useMoveIssue(issue.project_key)
  return (item: Issue, prev: Issue | null, next: Issue | null, order: Issue[]) => {
    const key = qk.issue(issue.key)
    const before = qc.getQueryData<IssueDetail>(key)
    qc.setQueryData<IssueDetail>(key, (d) => (d ? { ...d, [field]: order } : d))
    move.mutate({ issue: item, prev, next }, {
      onError: (e) => {
        if (before) qc.setQueryData(key, before)
        toast(errorText(t, e), 'err')
      },
      onSettled: () => qc.invalidateQueries({ queryKey: key }),
    })
  }
}
