// Estimate and version pickers/chips (issue panel, create dialog, cards, backlog rows).

import { createVersion, qk, type Estimation, type Version } from '../../api'
import { useQueryClient } from '@tanstack/react-query'
import { useRun } from '../../hooks/useRun'
import { formatDate, useLang, useT } from '../../i18n'
import { ESTIMATE_PRESETS, formatEstimate, parseEstimate } from '../../lib/estimates'
import { Picker, type PickerOption } from '../Picker'
import { IconChevronDown, IconGauge, IconPlus, IconTag } from '../ui'

/** Value prefix of the synthetic "create version …" option. */
const NEW_VERSION = '__new__:'

export function EstimatePicker({ value, mode, onChange, disabled, className = 'pill', caret = true }: {
  caret?: boolean
  value: number | null
  mode: Estimation
  onChange: (v: number | null) => void
  disabled?: boolean
  className?: string
}) {
  const t = useT()
  if (mode === 'none') return null
  const presets = ESTIMATE_PRESETS[mode]
  const options: PickerOption[] = [
    { value: '', label: t('est.none') },
    ...presets.map((n) => ({ value: String(n), label: formatEstimate(n, mode) })),
  ]
  if (value !== null && !presets.includes(value)) options.push({ value: String(value), label: formatEstimate(value, mode) })
  return (
    <Picker
      className={className}
      ariaLabel={t('est.label')}
      searchable
      searchPlaceholder={t('est.placeholder')}
      searchInputMode="decimal"
      width={220}
      disabled={disabled}
      value={value === null ? '' : String(value)}
      options={options}
      extraOption={(q) => {
        const n = parseEstimate(q)
        if (n === null || presets.includes(n)) return null
        return { value: String(n), label: t('est.set', { v: formatEstimate(n, mode) }) }
      }}
      onChange={(v) => onChange(v === '' ? null : Number(v))}
    >
      <IconGauge /><span className="label">{value === null ? t('est.none') : formatEstimate(value, mode)}</span>{caret && <span className="caret"><IconChevronDown /></span>}
    </Picker>
  )
}

/** Version picker; with `canCreate` the search text can create a new version inline. */
export function VersionPicker({ projectKey, versions, value, onChange, disabled, canCreate, className = 'pill', caret = true }: {
  caret?: boolean
  projectKey: string
  versions: Version[]
  value: number | null
  onChange: (v: number | null) => void
  disabled?: boolean
  canCreate?: boolean
  className?: string
}) {
  const t = useT()
  const lang = useLang()
  const qc = useQueryClient()
  const run = useRun()
  const current = versions.find((v) => v.id === value)
  const options: PickerOption[] = [
    { value: '', label: t('version.none') },
    ...sortVersions(versions).map((v) => ({
      value: String(v.id),
      label: v.name,
      dim: v.released,
      hint: v.released ? t('version.released') : v.release_date ? formatDate(v.release_date, lang) : undefined,
      icon: <IconTag />,
    })),
  ]
  const choose = async (v: string) => {
    if (!v.startsWith(NEW_VERSION)) {
      onChange(v === '' ? null : Number(v))
      return
    }
    const name = v.slice(NEW_VERSION.length)
    const res = await run(() => createVersion(projectKey, name), t('version.created', { name }))
    if (!res.ok) return
    await qc.invalidateQueries({ queryKey: qk.project(projectKey) })
    onChange(res.value.id)
  }
  return (
    <Picker
      className={className}
      ariaLabel={t('version.label')}
      searchable
      width={260}
      disabled={disabled}
      value={value === null ? '' : String(value)}
      options={options}
      extraOption={canCreate ? (q) => (versions.some((v) => v.name.toLowerCase() === q.toLowerCase()) ? null : { value: NEW_VERSION + q, label: t('version.create', { name: q }), icon: <IconPlus /> }) : undefined}
      onChange={choose}
    >
      <IconTag /><span className="label">{current?.name ?? t('version.none')}</span>{caret && <span className="caret"><IconChevronDown /></span>}
    </Picker>
  )
}

/** Unreleased versions first (stable within each group). */
export function sortVersions(versions: Version[]): Version[] {
  return [...versions].sort((a, b) => Number(a.released) - Number(b.released))
}

export function VersionChip({ version }: { version?: Version }) {
  if (!version) return null
  return <span className={`version-chip ${version.released ? 'released' : ''}`} title={version.name}><IconTag /><span>{version.name}</span></span>
}

export function EstimateChip({ value, mode }: { value: number | null; mode: Estimation }) {
  const t = useT()
  if (value === null || mode === 'none') return null
  return <span className="est-chip" title={t('est.label')}>{formatEstimate(value, mode)}</span>
}
