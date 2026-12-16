import { useId, useRef, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useWindowEvent } from '../../hooks/useWindowEvent'
import { escapeLeavesField } from '../../lib/keyboard'
import { IconX } from './icons'

/**
 * Centered dialog. Escape closes it — unless a picker menu inside handles it first, or the
 * focus is in a text field (then Escape only leaves the field, so typed text isn't lost).
 * Rendered into document.body, so the fixed backdrop always covers the whole viewport (a parent's
 * margins or transforms, e.g. inside a settings section, can't shrink it).
 */
export function Modal({ title, onClose, children, width = 520 }: { title: ReactNode; onClose: () => void; children: ReactNode; width?: number }) {
  const titleId = useId()
  const backdrop = useRef<HTMLDivElement>(null)
  useWindowEvent('keydown', (e) => {
    if (e.key !== 'Escape' || e.defaultPrevented) return
    if (document.querySelector('.menu, .dialog-backdrop')) return
    // a dialog opened from this one (e.g. a link to copy) closes first, on its own
    const all = document.querySelectorAll('.modal-backdrop')
    if (backdrop.current && all[all.length - 1] !== backdrop.current) return
    if (escapeLeavesField(e)) return
    onClose()
  })
  return createPortal(
    // pointerdown (not click: a text selection dragged out of the dialog must not close it;
    // not mousedown: iOS doesn't send it for taps on a plain backdrop).
    <div className="modal-backdrop" ref={backdrop} onPointerDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="modal" style={{ width }} role="dialog" aria-modal aria-labelledby={titleId}>
        <div className="modal-head">
          <h2 id={titleId}>{title}</h2>
          <button className="icon-btn" onClick={onClose} aria-label="close"><IconX /></button>
        </div>
        <div className="modal-body">{children}</div>
      </div>
    </div>,
    document.body,
  )
}
