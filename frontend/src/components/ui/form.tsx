import { useId, useState, type InputHTMLAttributes, type ReactNode } from 'react'
import { useT } from '../../i18n'
import { IconEye, IconEyeOff } from './icons'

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

/**
 * Password field with a button that shows the text (to read or copy what a password manager filled
 * in). Not wrapped in a <label> like Field: the toggle button must not become part of the label.
 */
export function PasswordField({ label, hint, ...props }: { label: ReactNode; hint?: ReactNode } & Omit<InputHTMLAttributes<HTMLInputElement>, 'type' | 'className' | 'id'>) {
  const t = useT()
  const id = useId()
  const [shown, setShown] = useState(false)
  return (
    <div className="field">
      <label className="field-label" htmlFor={id}>{label}</label>
      <span className="password-input">
        <input {...props} id={id} aria-describedby={hint ? `${id}-hint` : undefined} className="input" type={shown ? 'text' : 'password'}
          autoCapitalize="none" autoCorrect="off" spellCheck={false} />
        <button type="button" className="password-toggle" aria-label={t('user.showPassword')} title={shown ? t('user.hidePassword') : t('user.showPassword')} aria-pressed={shown} onClick={() => setShown(!shown)}>
          {shown ? <IconEyeOff /> : <IconEye />}
        </button>
      </span>
      {hint && <span className="field-hint" id={`${id}-hint`}>{hint}</span>}
    </div>
  )
}
