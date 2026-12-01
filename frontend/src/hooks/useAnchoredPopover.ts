import { useEffect, useLayoutEffect, useRef, type RefObject } from 'react'

export interface AnchoredPopoverHandlers {
  /** Positions the popover next to the anchor; false when the anchor is out of view. */
  place: () => boolean
  /** A pointer went down outside the anchor and the popover. */
  onOutside: () => void
  /** The anchor scrolled out of view or the window's width changed. */
  onLost: () => void
}

/**
 * Keeps a popover that is portalled to the body (so scroll containers never clip it) attached to its
 * anchor while `open`: a pointer down outside both calls onOutside; scrolling the page or a container
 * around the anchor re-places the popover (onLost once the anchor is out of view); a change of the
 * window's width calls onLost. Height changes only re-place: on phones the height changes whenever
 * the keyboard or the browser bars move. The latest handlers are always used.
 */
export function useAnchoredPopover(open: boolean, anchor: RefObject<Element | null>, popover: RefObject<Element | null>, handlers: AnchoredPopoverHandlers) {
  const h = useRef(handlers)
  useLayoutEffect(() => {
    h.current = handlers
  })

  useEffect(() => {
    if (!open) return
    // pointerdown (not mousedown): iOS only synthesizes mouse events for some tap targets
    const onDown = (e: PointerEvent) => {
      const target = e.target as Node
      if (popover.current?.contains(target) || anchor.current?.contains(target)) return
      h.current.onOutside()
    }
    const onScroll = (e: Event) => {
      const target = e.target
      if (target instanceof Node && popover.current?.contains(target)) return
      // A scroller that doesn't contain the anchor can't move it (e.g. a text field resetting
      // its scrollLeft on blur, or another list on the page).
      if (target instanceof Element && anchor.current && !target.contains(anchor.current)) return
      // The page or a container around the anchor scrolled (incl. iOS panning for the
      // keyboard): follow the anchor, give up only once it is out of view.
      if (!h.current.place()) h.current.onLost()
    }
    const startWidth = window.innerWidth
    const onResize = () => {
      if (window.innerWidth !== startWidth || !h.current.place()) h.current.onLost()
    }
    document.addEventListener('pointerdown', onDown)
    window.addEventListener('scroll', onScroll, true)
    window.addEventListener('resize', onResize)
    return () => {
      document.removeEventListener('pointerdown', onDown)
      window.removeEventListener('scroll', onScroll, true)
      window.removeEventListener('resize', onResize)
    }
  }, [open, anchor, popover])
}
