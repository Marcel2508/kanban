// Labels: coloured chips (cards, backlog rows, panel) and the multi-select picker.

import { useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { createLabel, qk, type Label, type ProjectData } from '../../api'
import { useInvalidate, useRun } from '../../hooks'
import { useT } from '../../i18n'
import { Picker, type PickerOption } from '../Picker'
import { IconChevronDown, IconPlus } from '../ui'

/** Value prefix of the synthetic "create label …" option. */
const NEW_LABEL = 'new:'

/** Longest label name the server accepts (planning.MaxLabelName). */
export const MAX_LABEL_NAME = 40

/** Whitespace-normalized name, as the server stores it. */
export const cleanLabelName = (s: string) => s.trim().replace(/\s+/g, ' ')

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

/**
 * Selection that saves one change at a time. Quick toggles build on the latest local choice (not
 * on the server value, which lags behind), only one save is in flight and the last choice wins.
 * Returns the selection to show, a setter and a getter for the latest choice (for async callers).
 */
export function useSerialSelection(value: number[], save: (ids: number[]) => unknown) {
  const [local, setLocal] = useState<number[] | null>(null)
  const current = local ?? value
  const latest = useRef(current)
  latest.current = current
  const pending = useRef<number[] | null>(null)
  const busy = useRef(false)

  const flush = async () => {
    if (busy.current) return
    busy.current = true
    try {
      while (pending.current) {
        const ids = pending.current
        pending.current = null
        await save(ids)
      }
    } finally {
      busy.current = false
      setLocal(null) // follow the server value again (fresh after a save, unchanged after an error)
    }
  }
  const set = (ids: number[]) => {
    latest.current = ids
    pending.current = ids
    setLocal(ids)
    void flush()
  }
  return [current, set, () => latest.current] as const
}

/** Multi-select for an issue's labels; with `canCreate` the search text can create a new label. */
export function LabelPicker({ projectKey, labels, value, onChange, disabled, canCreate, className = 'full' }: {
  projectKey: string
  labels: Label[]
  value: number[]
  /** may return a promise: the next change is only sent once it settled */
  onChange: (ids: number[]) => unknown
  disabled?: boolean
  canCreate?: boolean
  className?: string
}) {
  const t = useT()
  const run = useRun()
  const qc = useQueryClient()
  const invalidate = useInvalidate()
  const [selected, setSelected, latest] = useSerialSelection(value, onChange)
  const creating = useRef(false)
  // Ids of deleted labels can linger on the issue until it refetches; the server rejects them.
  const known = (ids: number[]) => ids.filter((id) => labels.some((l) => l.id === id))

  const create = async (name: string) => {
    if (creating.current) return // Enter pressed twice
    creating.current = true
    try {
      const res = await run(() => createLabel(projectKey, name), t('label.created', { name }))
      if (!res.ok) return
      // Show the new label right away; the refetch then brings the server's order.
      qc.setQueryData<ProjectData>(qk.project(projectKey), (d) => d && { ...d, labels: [...d.labels.filter((l) => l.id !== res.value.id), res.value] })
      invalidate.project(projectKey)
      setSelected([...known(latest()), res.value.id])
    } finally {
      creating.current = false
    }
  }

  const pick = (v: string) => {
    if (v.startsWith(NEW_LABEL)) {
      void create(v.slice(NEW_LABEL.length))
      return
    }
    const id = Number(v)
    const cur = known(latest())
    setSelected(cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id])
  }

  const createOption = (q: string): PickerOption | null => {
    const name = cleanLabelName(q)
    if (!name || name.length > MAX_LABEL_NAME || labels.some((l) => l.name.toLowerCase() === name.toLowerCase())) return null
    return { value: NEW_LABEL + name, label: t('label.create', { name }), icon: <IconPlus /> }
  }
  const shown = known(selected)

  return (
    <Picker
      className={className}
      ariaLabel={t('label.label')}
      searchable
      searchPlaceholder={canCreate ? t('label.searchOrCreate') : undefined}
      width={280}
      disabled={disabled}
      value=""
      multi={shown.map(String)}
      options={labels.map((l) => ({ value: String(l.id), label: l.name, icon: <LabelDot color={l.color} /> }))}
      onChange={pick}
      extraOption={canCreate ? createOption : undefined}
    >
      {shown.length > 0
        ? <LabelChips labels={labels} ids={shown} />
        : <span className="label muted">{t('label.none')}</span>}
      <span className="caret"><IconChevronDown /></span>
    </Picker>
  )
}
