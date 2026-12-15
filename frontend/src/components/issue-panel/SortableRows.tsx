import { DragDropContext, Draggable, Droppable, type DropResult } from '@hello-pangea/dnd'
import { useCallback, useRef, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { qk, type Issue, type IssueDetail } from '../../api'
import { useMoveIssue, usePointerDuringDrag } from '../../hooks'
import { errorText, useT } from '../../i18n'
import { neighbours } from '../../lib/ranking'
import { toast } from '../ui'

export type SortableDrop =
  | { kind: 'out'; item: Issue }
  | { kind: 'reorder'; item: Issue; prev: Issue | null; next: Issue | null; order: Issue[] }

/** How far outside the list the pointer must be for "out" (overshooting the first or last place is not). */
export const OUT_MARGIN = 24

/** Whether the point (x, y) is more than OUT_MARGIN outside the box. */
export function isOutside(b: Pick<DOMRect, 'left' | 'right' | 'top' | 'bottom'>, x: number, y: number): boolean {
  return x < b.left - OUT_MARGIN || x > b.right + OUT_MARGIN || y < b.top - OUT_MARGIN || y > b.bottom + OUT_MARGIN
}

/**
 * What a drag in a sortable list did: let go with the pointer well outside it (out, `outside`; wherever the
 * row was grabbed), at another position (reorder: its new neighbours and the new order), or nothing
 * (cancelled, same place, just off the list's edge).
 */
export function sortableDrop(items: Issue[], r: Pick<DropResult, 'reason' | 'draggableId' | 'source' | 'destination'>, outside: boolean): SortableDrop | null {
  if (r.reason !== 'DROP') return null // cancelled (Escape)
  const item = items.find((i) => String(i.id) === r.draggableId)
  if (!item) return null
  if (outside) return { kind: 'out', item }
  if (!r.destination || r.destination.index === r.source.index) return null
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
 * whose rows can be pulled out of it.
 */
export function SortableRows({ id, items, canDrag, onReorder, onDragOut, row, children, className }: Props) {
  const list = useRef<HTMLDivElement | null>(null)
  const locate = useCallback((x: number, y: number) => {
    const b = list.current?.getBoundingClientRect()
    return !!b && isOutside(b, x, y)
  }, [])
  const pointer = usePointerDuringDrag(locate, false)
  const onDragEnd = (r: DropResult) => {
    const d = sortableDrop(items, r, pointer.current())
    pointer.stop()
    if (d?.kind === 'out') onDragOut(d.item)
    if (d?.kind === 'reorder') onReorder(d.item, d.prev, d.next, d.order)
  }
  return (
    <DragDropContext onDragStart={pointer.start} onDragEnd={onDragEnd}>
      {/* the pointer outside: no place in the list, the rows close up */}
      <Droppable droppableId={id} isDropDisabled={!canDrag || pointer.value}>
        {(dp) => (
          <div ref={(el) => { dp.innerRef(el); list.current = el }} {...dp.droppableProps} className={className}>
            {items.map((item, index) => (
              <Draggable key={item.id} draggableId={String(item.id)} index={index} isDragDisabled={!canDrag}>
                {(p, s) => (
                  <div
                    ref={p.innerRef}
                    {...p.draggableProps}
                    {...p.dragHandleProps}
                    className={`sortable-row ${s.isDragging ? 'dragging' : ''} ${s.isDragging && pointer.value ? 'drag-out' : ''}`}
                  >
                    {row(item)}
                  </div>
                )}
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
 * Reordering an open issue's subtasks or an epic's issues: shows the new order at once, then moves the
 * dragged issue between its new neighbours (the same rank as on the board and in the backlog).
 */
export function usePanelReorder(issue: IssueDetail, field: 'subtasks' | 'children'): (item: Issue, prev: Issue | null, next: Issue | null, order: Issue[]) => Promise<void> {
  const t = useT()
  const qc = useQueryClient()
  const move = useMoveIssue(issue.project_key)
  return async (item: Issue, prev: Issue | null, next: Issue | null, order: Issue[]) => {
    const key = qk.issue(issue.key)
    // Cancel first, then write: a cancelled fetch puts its old data back, so it must be done before the
    // new order goes in (else a refetch of an earlier move would undo this one on screen).
    await qc.cancelQueries({ queryKey: key })
    const before = qc.getQueryData<IssueDetail>(key)
    qc.setQueryData<IssueDetail>(key, (d) => (d ? { ...d, [field]: order } : d))
    // Awaited here, not as mutate() callbacks: those are skipped once the panel closed meanwhile.
    // If this move fails while a later one is pending, the rollback briefly shows the older order;
    // the refetch in `finally` sets it right.
    try {
      await move.mutateAsync({ issue: item, prev, next })
    } catch (e) {
      if (before) qc.setQueryData(key, before)
      toast(errorText(t, e), 'err')
    } finally {
      qc.invalidateQueries({ queryKey: key })
    }
  }
}
