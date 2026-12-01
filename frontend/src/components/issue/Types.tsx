// Issue types (Task, Bug, Story …): coloured icons and the picker.

import type { ReactNode } from 'react'
import type { IssueType, TypeIcon as TypeIconName } from '../../api'
import { useT } from '../../i18n'
import { Picker } from '../Picker'
import { IconChevronDown } from '../ui'

const S = ({ children }: { children: ReactNode }) => (
  <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden>{children}</svg>
)

const GLYPHS: Record<TypeIconName, ReactNode> = {
  task: <S><rect x="2.5" y="2.5" width="11" height="11" rx="2.5" /><path d="M5.5 8.2l1.8 1.8 3.3-3.6" /></S>,
  bug: <S><ellipse cx="8" cy="9.2" rx="3.1" ry="3.9" /><path d="M8 6v7M4.9 8H2.6M13.4 8h-2.3M4.9 11H2.6M13.4 11h-2.3M6.2 3.1l.9 1.7M9.8 3.1l-.9 1.7" /></S>,
  story: <S><path d="M4.5 2.5h7v11L8 10.6l-3.5 2.9z" /></S>,
  feature: <S><path d="M8 2.2l1.75 3.6 3.95.55-2.85 2.75.7 3.9L8 11.15 4.45 13l.7-3.9L2.3 6.35l3.95-.55z" /></S>,
  epic: <S><path d="M9 1.8L3.8 9h3.7L7 14.2 12.2 7H8.5z" /></S>,
  improvement: <S><circle cx="8" cy="8" r="5.8" /><path d="M8 11V5.3M5.6 7.5L8 5.1l2.4 2.4" /></S>,
  question: <S><circle cx="8" cy="8" r="5.8" /><path d="M6.4 6.4a1.7 1.7 0 113 1.1c-.6.5-1.4.8-1.4 1.8" /><circle cx="8" cy="11.3" r=".45" fill="currentColor" /></S>,
  chore: <S><path d="M10.6 2.4a3 3 0 00-2.9 3.9L2.8 11.2a1.4 1.4 0 002 2l4.9-4.9a3 3 0 003.9-2.9l-1.8 1.8-1.9-.4-.4-1.9z" /></S>,
}

export const TYPE_ICONS = Object.keys(GLYPHS) as TypeIconName[]

export function typeOf(types: IssueType[], id: number | null | undefined): IssueType | undefined {
  return id == null ? undefined : types.find((t) => t.id === id)
}

/**
 * The icon of a type in its colour (an icon name and colour work too, e.g. in the settings).
 * With `keepSpace`, an issue without type gets an empty slot of the same width (aligned list columns).
 */
export function TypeIcon({ type, icon, color, title, keepSpace }: { type?: IssueType; icon?: TypeIconName; color?: string; title?: string; keepSpace?: boolean }) {
  const i = type?.icon ?? icon
  if (!i) return keepSpace ? <span className="type-icon type-none" aria-hidden /> : null
  return <span className={`type-icon lc-${type?.color ?? color ?? 'gray'}`} title={title ?? type?.name}>{GLYPHS[i] ?? GLYPHS.task}</span>
}

/** Issue type picker (panel, create dialog); "no type" is always offered (a type is optional). */
export function TypePicker({ types, value, onChange, disabled, className = 'pill', caret = true, noEpic = false }: {
  types: IssueType[]
  /** leave out the epic type (the issue cannot become an epic, e.g. it has or is a subtask) */
  noEpic?: boolean
  value: number | null
  onChange: (id: number | null) => void
  disabled?: boolean
  className?: string
  caret?: boolean
}) {
  const t = useT()
  const current = typeOf(types, value)
  return (
    <Picker
      className={className}
      ariaLabel={t('type.label')}
      disabled={disabled}
      value={value ? String(value) : ''}
      options={[
        ...types.filter((x) => !(noEpic && x.is_epic && x.id !== value)).map((x) => ({ value: String(x.id), label: x.name, icon: <TypeIcon type={x} /> })),
        { value: '', label: t('type.none') },
      ]}
      onChange={(v) => onChange(v ? Number(v) : null)}
    >
      {current && <TypeIcon type={current} />}
      <span className="label">{current?.name ?? t('type.none')}</span>
      {caret && <span className="caret"><IconChevronDown /></span>}
    </Picker>
  )
}
