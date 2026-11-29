// Small inline editors shared by the project settings tabs (lanes, versions, labels, types).

import { useEffect, useState, type ReactNode } from 'react'
import { LABEL_COLORS, type LabelColor } from '../../api'
import { LabelDot } from '../../components/issue/Labels'
import { Picker } from '../../components/Picker'
import { IconChevronDown } from '../../components/ui'
import { useT, type TKey } from '../../i18n'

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

/** Colour of a label or issue type; `auto` shows "server picks one" (new labels). */
export function ColorPicker({ value, onChange, disabled, auto }: { value: LabelColor; onChange: (c: LabelColor) => void; disabled?: boolean; auto?: boolean }) {
  const t = useT()
  return (
    <Picker
      className="as-input-sm color-picker"
      ariaLabel={t('label.color')}
      width={180}
      disabled={disabled}
      value={auto ? '' : value}
      options={LABEL_COLORS.map((c) => ({ value: c, label: t(`label.c.${c}` as TKey), icon: <LabelDot color={c} /> }))}
      onChange={(c) => onChange(c as LabelColor)}
    >
      {auto ? <span className="label-dot auto" aria-hidden /> : <LabelDot color={value} />}
      <span className="caret"><IconChevronDown /></span>
    </Picker>
  )
}
