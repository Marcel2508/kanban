// @vitest-environment jsdom
import { act, render } from '@testing-library/react'
import type { DragStart, DropResult } from '@hello-pangea/dnd'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { issue } from '../../test/fixtures'
import { OUT_MARGIN, SortableRows } from './SortableRows'

// Dragging itself needs a browser: this seam hands the test the list's drag callbacks.
let ctx: { onDragStart: (s: DragStart) => void; onDragEnd: (r: DropResult) => void } | null = null
vi.mock('@hello-pangea/dnd', () => ({
  DragDropContext: ({ onDragStart, onDragEnd, children }: { onDragStart: (s: DragStart) => void; onDragEnd: (r: DropResult) => void; children: ReactNode }) => {
    ctx = { onDragStart, onDragEnd }
    return children
  },
  Droppable: ({ children }: { children: (p: unknown, s: unknown) => ReactNode }) =>
    children({ innerRef: () => {}, droppableProps: {}, placeholder: null }, {}),
  Draggable: ({ children }: { children: (p: unknown, s: unknown) => ReactNode }) =>
    children({ innerRef: () => {}, draggableProps: {}, dragHandleProps: null }, { isDragging: false }),
}))

const a = issue({ id: 1, key: 'WEB-1' })
const b = issue({ id: 2, key: 'WEB-2' })
const c = issue({ id: 3, key: 'WEB-3' })
const start = { draggableId: '2', source: { droppableId: 'l', index: 1 } } as DragStart
const end = (to: number | null) =>
  ({ reason: 'DROP', draggableId: '2', source: { droppableId: 'l', index: 1 }, destination: to === null ? null : { droppableId: 'l', index: to } }) as DropResult
// jsdom lays nothing out: the list's box is 0×0 at the top left corner
const pointerAt = (x: number) => act(() => { window.dispatchEvent(new MouseEvent('pointermove', { clientX: x, clientY: 0 })) })

describe('SortableRows', () => {
  const onReorder = vi.fn()
  const onDragOut = vi.fn()
  beforeEach(() => {
    onReorder.mockReset()
    onDragOut.mockReset()
    render(<SortableRows id="l" items={[a, b, c]} canDrag onReorder={onReorder} onDragOut={onDragOut} row={(i) => i.key} />)
  })

  it('a row let go well outside the list is pulled out', () => {
    act(() => ctx!.onDragStart(start))
    pointerAt(OUT_MARGIN + 10)
    act(() => ctx!.onDragEnd(end(null)))
    expect(onDragOut).toHaveBeenCalledWith(b)
    expect(onReorder).not.toHaveBeenCalled()
  })

  it('a row let go with the pointer just off the list goes to its new place, or stays', () => {
    act(() => ctx!.onDragStart(start))
    pointerAt(OUT_MARGIN + 10)
    pointerAt(OUT_MARGIN - 4) // and back
    act(() => ctx!.onDragEnd(end(0)))
    expect(onReorder).toHaveBeenCalledWith(b, null, a, [b, a, c])
    act(() => ctx!.onDragStart(start))
    pointerAt(OUT_MARGIN - 4)
    act(() => ctx!.onDragEnd(end(null)))
    expect(onDragOut).not.toHaveBeenCalled()
  })

  it('a row let go well outside is pulled out even where the library still sees it in the list', () => {
    act(() => ctx!.onDragStart(start))
    pointerAt(OUT_MARGIN + 10)
    act(() => ctx!.onDragEnd(end(0)))
    expect(onDragOut).toHaveBeenCalledWith(b)
    expect(onReorder).not.toHaveBeenCalled()
  })
})
