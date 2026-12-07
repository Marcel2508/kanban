import { useEffect, useState, type ReactNode } from 'react'

/**
 * Inline rename field: saves the trimmed name on blur or Enter, reverts when it is empty or
 * unchanged, and follows server updates (e.g. from other users).
 */
export function NameInput({ value, onSave, ariaLabel, disabled, maxLength, className = '', preview }: {
  value: string
  onSave: (name: string) => void
  ariaLabel: string
  disabled?: boolean
  maxLength?: number
  className?: string
  /** rendered right after the field with the name being typed (e.g. a label chip) */
  preview?: (draft: string) => ReactNode
}) {
  const [v, setV] = useState(value)
  useEffect(() => setV(value), [value])
  return (
    <>
      <input className={`input input-sm ${className}`} aria-label={ariaLabel} disabled={disabled} value={v} maxLength={maxLength}
        onChange={(e) => setV(e.target.value)}
        onBlur={() => { if (v.trim() && v.trim() !== value) onSave(v.trim()); else setV(value) }}
        onKeyDown={(e) => e.key === 'Enter' && e.currentTarget.blur()} />
      {preview?.(v.trim() || value)}
    </>
  )
}
