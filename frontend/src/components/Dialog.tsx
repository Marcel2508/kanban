import { useEffect, useRef, useState } from 'react'
import { useT } from '../i18n'

interface DialogRequest {
  title: string
  message?: string
  confirmLabel?: string
  /** label of the button that answers "no" (default: Cancel) */
  cancelLabel?: string
  danger?: boolean
  /** when set, the user must type this exact text to enable the confirm button */
  expect?: string
  resolve: (ok: boolean) => void
}

let push: ((r: DialogRequest) => void) | null = null

/** Styled replacement for window.confirm. Resolves true when confirmed. */
export function confirmDialog(opts: Omit<DialogRequest, 'resolve'>): Promise<boolean> {
  return new Promise((resolve) => {
    if (push) push({ ...opts, resolve })
    else resolve(window.confirm(opts.title))
  })
}

export function DialogHost() {
  const t = useT()
  const [req, setReq] = useState<DialogRequest | null>(null)
  const [typed, setTyped] = useState('')
  const okRef = useRef<HTMLButtonElement>(null)
  const inputRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    push = (r) => { setTyped(''); setReq(r) }
    return () => { push = null }
  }, [])

  useEffect(() => {
    if (!req) return
    if (req.expect) inputRef.current?.focus()
    else okRef.current?.focus()
  }, [req])

  if (!req) return null
  const done = (ok: boolean) => {
    req.resolve(ok)
    setReq(null)
  }
  const blocked = !!req.expect && typed.trim().toUpperCase() !== req.expect.toUpperCase()

  return (
    <div
      className="modal-backdrop dialog-backdrop"
      onPointerDown={(e) => e.target === e.currentTarget && done(false)}
      onKeyDown={(e) => { if (e.key === 'Escape') { e.stopPropagation(); done(false) } }}
    >
      <div className="modal dialog" role="alertdialog" aria-modal aria-labelledby="dlg-title">
        <div className="dialog-body">
          {req.danger && (
            <span className="dialog-icon" aria-hidden>
              <svg viewBox="0 0 16 16" width="18" height="18" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round"><path d="M8 2.2l6.3 11H1.7z" /><path d="M8 6.5v3M8 11.6v.1" /></svg>
            </span>
          )}
          <div className="dialog-text">
            <h2 id="dlg-title">{req.title}</h2>
            {req.message && <p>{req.message}</p>}
            {req.expect && (
              <input
                ref={inputRef}
                className="input mono"
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
                value={typed}
                placeholder={req.expect}
                aria-label={t('dialog.typeToConfirm', { v: req.expect })}
                onChange={(e) => setTyped(e.target.value)}
                onKeyDown={(e) => { if (e.key === 'Enter' && !blocked) done(true) }}
              />
            )}
          </div>
        </div>
        <div className="dialog-actions">
          <button className="btn" onClick={() => done(false)}>{req.cancelLabel ?? t('app.cancel')}</button>
          <button ref={okRef} className={`btn ${req.danger ? 'btn-danger' : 'btn-primary'}`} disabled={blocked} onClick={() => done(true)}>
            {req.confirmLabel ?? t('app.yes')}
          </button>
        </div>
      </div>
    </div>
  )
}
