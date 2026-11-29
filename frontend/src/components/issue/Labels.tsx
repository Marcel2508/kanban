// Labels: coloured chips (cards, backlog rows, panel) and the multi-select picker.

import { createLabel, type Label } from '../../api'
import { useInvalidate, useRun } from '../../hooks'
import { useT } from '../../i18n'
import { Picker } from '../Picker'
import { IconChevronDown, IconPlus } from '../ui'

/** Value prefix of the synthetic "create label …" option. */
const NEW_LABEL = 'new:'

/** The labels among `labels` whose id is in `ids`, in the project's (alphabetical) order. */
export function labelsOf(labels: Label[], ids: readonly number[] | undefined): Label[] {
  if (!ids?.length) return []
  return labels.filter((l) => ids.includes(l.id))
}

export function LabelDot({ color }: { color: string }) {
  return <span className={`label-dot lc-${color}`} aria-hidden />
}

/** Chips for an issue's labels; with `max`, the rest collapses into "+n". */
export function LabelChips({ labels, ids, max }: { labels: Label[]; ids: readonly number[] | undefined; max?: number }) {
  const list = labelsOf(labels, ids)
  if (list.length === 0) return null
  const shown = max && list.length > max ? list.slice(0, max) : list
  const rest = list.length - shown.length
  return (
    <span className="label-chips">
      {shown.map((l) => <span key={l.id} className={`label-chip lc-${l.color}`} title={l.name}>{l.name}</span>)}
      {rest > 0 && <span className="label-chip lc-gray" title={list.slice(shown.length).map((l) => l.name).join(', ')}>+{rest}</span>}
    </span>
  )
}

/** Multi-select for an issue's labels; with `canCreate` the search text can create a new label. */
export function LabelPicker({ projectKey, labels, value, onChange, disabled, canCreate, className = 'full' }: {
  projectKey: string
  labels: Label[]
  value: number[]
  onChange: (ids: number[]) => void
  disabled?: boolean
  canCreate?: boolean
  className?: string
}) {
  const t = useT()
  const run = useRun()
  const invalidate = useInvalidate()

  const pick = async (v: string) => {
    if (v.startsWith(NEW_LABEL)) {
      const name = v.slice(NEW_LABEL.length)
      const res = await run(() => createLabel(projectKey, name), t('label.created', { name }))
      if (!res.ok) return
      invalidate.project(projectKey)
      onChange([...value, res.value.id])
      return
    }
    const id = Number(v)
    onChange(value.includes(id) ? value.filter((x) => x !== id) : [...value, id])
  }

  return (
    <Picker
      className={className}
      ariaLabel={t('label.label')}
      searchable
      searchPlaceholder={canCreate ? t('label.searchOrCreate') : undefined}
      width={280}
      disabled={disabled}
      value=""
      multi={value.map(String)}
      options={labels.map((l) => ({ value: String(l.id), label: l.name, icon: <LabelDot color={l.color} /> }))}
      onChange={pick}
      extraOption={canCreate ? (q) => (labels.some((l) => l.name.toLowerCase() === q.toLowerCase()) ? null : { value: NEW_LABEL + q, label: t('label.create', { name: q }), icon: <IconPlus /> }) : undefined}
    >
      {value.length > 0
        ? <LabelChips labels={labels} ids={value} />
        : <span className="label muted">{t('label.none')}</span>}
      <span className="caret"><IconChevronDown /></span>
    </Picker>
  )
}
