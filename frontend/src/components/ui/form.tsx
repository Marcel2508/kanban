import type { ReactNode } from 'react'

/** Label + control + optional hint, stacked. */
export function Field({ label, hint, children }: { label: ReactNode; hint?: ReactNode; children: ReactNode }) {
  return (
    <label className="field">
      <span className="field-label">{label}</span>
      {children}
      {hint && <span className="field-hint">{hint}</span>}
    </label>
  )
}

/** Inline error message (renders nothing without an error). */
export function ErrorNote({ error }: { error: string | null | undefined }) {
  if (!error) return null
  return <div className="error-note" role="alert">{error}</div>
}

/** Accessible on/off switch button. */
export function Switch({ checked, onChange, label, disabled }: { checked: boolean; onChange: (v: boolean) => void; label: string; disabled?: boolean }) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      className={`switch ${checked ? 'on' : ''}`}
      onClick={() => onChange(!checked)}
    >
      <span className="switch-knob" />
    </button>
  )
}

/** Checkbox with a bold title and a muted explanation (settings toggles). */
export function Toggle({ checked, onChange, disabled, title, hint }: { checked: boolean; onChange: (v: boolean) => void; disabled?: boolean; title: ReactNode; hint?: ReactNode }) {
  return (
    <label className="toggle">
      <input type="checkbox" disabled={disabled} checked={checked} onChange={(e) => onChange(e.target.checked)} />
      <span>
        <strong>{title}</strong>
        {hint && <span className="muted small">{hint}</span>}
      </span>
    </label>
  )
}
