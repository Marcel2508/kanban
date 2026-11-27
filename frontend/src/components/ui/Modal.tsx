import type { ReactNode } from 'react'
import { useWindowEvent } from '../../hooks/useWindowEvent'
import { escapeLeavesField } from '../../lib/keyboard'
import { IconX } from './icons'

/**
 * Centered dialog. Escape closes it — unless a picker menu inside handles it first, or the
 * focus is in a text field (then Escape only leaves the field, so typed text isn't lost).
 */
export function Modal({ title, onClose, children, width = 520 }: { title: ReactNode; onClose: () => void; children: ReactNode; width?: number }) {
  useWindowEvent('keydown', (e) => {
    if (e.key !== 'Escape' || e.defaultPrevented) return
    if (document.querySelector('.menu')) return
    if (escapeLeavesField(e)) return
    onClose()
  })
  return (
    <div className="modal-backdrop" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="modal" style={{ width }} role="dialog" aria-modal>
        <div className="modal-head">
          <h2>{title}</h2>
          <button className="icon-btn" onClick={onClose} aria-label="close"><IconX /></button>
        </div>
        <div className="modal-body">{children}</div>
      </div>
    </div>
  )
}
