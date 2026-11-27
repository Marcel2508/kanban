import { useQueryClient } from '@tanstack/react-query'
import { post, type Estimation, type Version } from '../api'
import { errorText, formatDate, useLang, useT } from '../i18n'
import { Picker, type PickerOption } from './Picker'
import { formatEstimate, IconChevronDown, IconGauge, IconPlus, IconTag, toast } from './ui'

const QUICK: Record<'points' | 'hours', number[]> = {
  points: [1, 2, 3, 5, 8, 13, 21],
  hours: [1, 2, 4, 8, 16, 24, 40],
}

export function parseEstimate(q: string): number | null {
  const n = Number(q.replace(',', '.'))
  if (!Number.isFinite(n) || n < 0 || n > 9999) return null
  return Math.round(n * 100) / 100
}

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
  const options: PickerOption[] = [
    { value: '', label: t('est.none') },
    ...QUICK[mode].map((n) => ({ value: String(n), label: formatEstimate(n, mode) })),
  ]
  if (value !== null && !QUICK[mode].includes(value)) options.push({ value: String(value), label: formatEstimate(value, mode) })
  return (
    <Picker
      className={className}
      ariaLabel={t('est.label')}
      searchable
      searchPlaceholder={t('est.placeholder')}
      width={220}
      disabled={disabled}
      value={value === null ? '' : String(value)}
      options={options}
      extraOption={(q) => {
        const n = parseEstimate(q)
        if (n === null || QUICK[mode].includes(n)) return null
        return { value: String(n), label: t('est.set', { v: formatEstimate(n, mode) }) }
      }}
      onChange={(v) => onChange(v === '' ? null : Number(v))}
    >
      <IconGauge /><span className="label">{value === null ? t('est.none') : formatEstimate(value, mode)}</span>{caret && <span className="caret"><IconChevronDown /></span>}
    </Picker>
  )
}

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
  const current = versions.find((v) => v.id === value)
  const sorted = [...versions].sort((a, b) => Number(a.released) - Number(b.released))
  const options: PickerOption[] = [
    { value: '', label: t('version.none') },
    ...sorted.map((v) => ({
      value: String(v.id),
      label: v.name,
      dim: v.released,
      hint: v.released ? t('version.released') : v.release_date ? formatDate(v.release_date, lang) : undefined,
      icon: <IconTag />,
    })),
  ]
  const choose = async (v: string) => {
    if (v.startsWith('__new__:')) {
      const name = v.slice(8)
      try {
        const created = await post<Version>(`/projects/${projectKey}/versions`, { name })
        await qc.invalidateQueries({ queryKey: ['project', projectKey] })
        toast(t('version.created', { name }))
        onChange(created.id)
      } catch (e) {
        toast(errorText(t, e), 'err')
      }
      return
    }
    onChange(v === '' ? null : Number(v))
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
      extraOption={canCreate ? (q) => (versions.some((v) => v.name.toLowerCase() === q.toLowerCase()) ? null : { value: '__new__:' + q, label: t('version.create', { name: q }), icon: <IconPlus /> }) : undefined}
      onChange={choose}
    >
      <IconTag /><span className="label">{current?.name ?? t('version.none')}</span>{caret && <span className="caret"><IconChevronDown /></span>}
    </Picker>
  )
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
