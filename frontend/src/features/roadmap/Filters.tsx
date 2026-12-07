// The roadmap's filters (they decide what the timeline, the phone list and the PDF show): status,
// version, labels (with / without), period, release flags, the epics hidden by hand, and whether
// progress is shown (off for views meant for customers).

import { useMemo, useState } from 'react'
import type { Label, Version } from '../../api'
import { Picker, Select } from '../../components/Picker'
import { LabelDot } from '../../components/issue/Labels'
import { Field, IconChevronDown, Modal } from '../../components/ui'
import { useLang, useT } from '../../i18n'
import type { EpicRow } from './model'
import { addMonths, fullDate, longMonth, startOfMonth } from './scale'
import { NEXT_MONTHS, toggleIn, toggleRelease, type ReleaseChoice, type RoadmapView } from './view'

interface Props {
  view: RoadmapView
  onChange: (v: RoadmapView) => void
  labels: Label[]
  versions: Version[]
  releases: ReleaseChoice[]
  /** filtered epics hidden by hand */
  hidden: EpicRow[]
  today: string
}

export function RoadmapFilters({ view, onChange, labels, versions, releases, hidden, today }: Props) {
  const t = useT()
  const lang = useLang()
  const [fixedOpen, setFixedOpen] = useState(false)
  const set = (p: Partial<RoadmapView>) => onChange({ ...view, ...p })

  const labelPill = (which: 'withLabels' | 'withoutLabels', title: string) => {
    const ids = view[which]
    const chosen = labels.filter((l) => ids.includes(l.id))
    const text = chosen.length === 0 ? title
      : `${title}: ${chosen.length > 2 ? t('roadmap.labelsMore', { a: chosen.slice(0, 2).map((l) => l.name).join(', '), n: chosen.length - 2 }) : chosen.map((l) => l.name).join(', ')}`
    return (
      <Picker
        className={`pill ${chosen.length ? 'active' : ''}`}
        ariaLabel={title}
        value=""
        multi={ids.map(String)}
        searchable={labels.length > 8}
        onChange={(v) => set({ [which]: toggleIn(ids, Number(v)) })}
        options={labels.map((l) => ({ value: String(l.id), label: l.name, icon: <LabelDot color={l.color} /> }))}
      >
        <span className="label">{text}</span>
        <span className="caret"><IconChevronDown /></span>
      </Picker>
    )
  }

  const p = view.period
  const periodText = p.kind === 'next' ? t('roadmap.period.next', { n: p.months })
    : p.kind === 'fixed' ? `${longMonth(p.from, lang)} – ${longMonth(p.to, lang)}` : `${t('roadmap.period')}: ${t('roadmap.period.auto')}`
  // the chosen fixed period is an entry of its own: "Fixed period …" then always opens the dialog
  const periodValue = p.kind === 'next' ? `next:${p.months}` : p.kind === 'fixed' ? 'fixed:current' : 'auto'
  const periodOptions = [
    { value: 'auto', label: t('roadmap.period.auto') },
    ...NEXT_MONTHS.map((n) => ({ value: `next:${n}`, label: t('roadmap.period.next', { n }) })),
    // a "next" from the URL that is not among the choices stays visible as chosen
    ...(p.kind === 'next' && !NEXT_MONTHS.includes(p.months) ? [{ value: periodValue, label: t('roadmap.period.next', { n: p.months }) }] : []),
    ...(p.kind === 'fixed' ? [{ value: periodValue, label: `${longMonth(p.from, lang)} – ${longMonth(p.to, lang)}` }] : []),
    { value: 'fixed', label: t('roadmap.period.fixed') },
  ]
  const choosePeriod = (v: string) => {
    if (v === 'auto') set({ period: { kind: 'auto' } })
    else if (v === 'fixed') setFixedOpen(true)
    else if (v.startsWith('next:')) set({ period: { kind: 'next', months: Number(v.slice(5)) } })
  }

  const versionLabel = view.version === 'all' ? `${t('roadmap.version')}: ${t('roadmap.version.all')}`
    : view.version === 'none' ? t('roadmap.version.none')
      : versions.find((v) => String(v.id) === view.version)?.name ?? t('roadmap.version')
  const shownReleases = releases.filter((r) => r.shown)

  return (
    <>
      <Picker
        className={`pill ${view.status !== 'open' ? 'active' : ''}`}
        ariaLabel={t('roadmap.status')}
        value={view.status}
        onChange={(v) => set({ status: v === 'all' ? 'all' : 'open' })}
        options={[{ value: 'all', label: t('roadmap.status.all') }, { value: 'open', label: t('roadmap.status.open') }]}
      >
        <span className="label">{t('roadmap.status')}: {view.status === 'open' ? t('roadmap.status.open') : t('roadmap.status.all')}</span>
        <span className="caret"><IconChevronDown /></span>
      </Picker>
      {versions.length > 0 && (
        <Picker
          className={`pill ${view.version !== 'all' ? 'active' : ''}`}
          ariaLabel={t('roadmap.version')}
          value={view.version}
          searchable={versions.length > 8}
          onChange={(v) => set({ version: v })}
          options={[
            { value: 'all', label: t('roadmap.version.all') },
            { value: 'none', label: t('roadmap.version.none') },
            ...versions.map((v) => ({ value: String(v.id), label: v.name, dim: v.released })),
          ]}
        >
          <span className="label">{versionLabel}</span>
          <span className="caret"><IconChevronDown /></span>
        </Picker>
      )}
      {labels.length > 0 && labelPill('withLabels', t('roadmap.with'))}
      {labels.length > 0 && labelPill('withoutLabels', t('roadmap.without'))}
      <Picker className={`pill ${p.kind !== 'auto' ? 'active' : ''}`} ariaLabel={t('roadmap.period')} value={periodValue} onChange={choosePeriod} options={periodOptions}>
        <span className="label">{periodText}</span>
        <span className="caret"><IconChevronDown /></span>
      </Picker>
      {releases.length > 0 && (
        <Picker
          className={`pill ${view.showReleases.length || view.hideReleases.length ? 'active' : ''}`}
          ariaLabel={t('roadmap.releases')}
          value=""
          multi={shownReleases.map((r) => String(r.version.id))}
          searchable={releases.length > 8}
          onChange={(v) => {
            const c = releases.find((r) => String(r.version.id) === v)
            if (c) onChange(toggleRelease(view, c))
          }}
          options={releases.map((r) => ({ value: String(r.version.id), label: r.version.name, hint: fullDate(r.version.release_date, lang), dim: r.version.released }))}
        >
          <span className="label">{t('roadmap.releases.count', { n: shownReleases.length, m: releases.length })}</span>
          <span className="caret"><IconChevronDown /></span>
        </Picker>
      )}
      <Picker
        className={`pill ${view.progress ? '' : 'active'}`}
        ariaLabel={t('roadmap.progress')}
        value={view.progress ? 'shown' : 'hidden'}
        onChange={(v) => set({ progress: v === 'shown' })}
        options={[{ value: 'shown', label: t('roadmap.progress.show') }, { value: 'hidden', label: t('roadmap.progress.hide') }]}
      >
        <span className="label">{t('roadmap.progress')}: {view.progress ? t('roadmap.progress.shown') : t('roadmap.progress.hidden')}</span>
        <span className="caret"><IconChevronDown /></span>
      </Picker>
      {hidden.length > 0 && (
        <Picker
          className="pill active"
          ariaLabel={t('roadmap.hiddenCount', { n: hidden.length })}
          value=""
          multi={hidden.map((r) => r.epic.key)}
          onChange={(k) => set({ hidden: k === '*' ? [] : view.hidden.filter((x) => x !== k) })}
          options={[{ value: '*', label: t('roadmap.showAll') }, ...hidden.map((r) => ({ value: r.epic.key, label: r.epic.title, hint: r.epic.key }))]}
        >
          <span className="label">{t('roadmap.hiddenCount', { n: hidden.length })}</span>
          <span className="caret"><IconChevronDown /></span>
        </Picker>
      )}
      {fixedOpen && (
        <FixedPeriodDialog
          initial={p.kind === 'fixed' ? p : null}
          today={today}
          onClose={() => setFixedOpen(false)}
          onApply={(from, to) => { setFixedOpen(false); set({ period: { kind: 'fixed', from, to } }) }}
        />
      )}
    </>
  )
}

/** From and to month of a fixed period. */
function FixedPeriodDialog({ initial, today, onClose, onApply }: {
  initial: { from: string; to: string } | null
  today: string
  onClose: () => void
  onApply: (from: string, to: string) => void
}) {
  const t = useT()
  const lang = useLang()
  const month = startOfMonth(today)
  const [from, setFrom] = useState(initial?.from ?? month.slice(0, 7))
  const [to, setTo] = useState(initial?.to ?? addMonths(month, 5).slice(0, 7))
  const months = useMemo(() => {
    const out: { value: string; label: string }[] = []
    for (let m = addMonths(month, -24); m <= addMonths(month, 36); m = addMonths(m, 1)) out.push({ value: m.slice(0, 7), label: longMonth(m, lang) })
    // a period from the URL outside this list stays selectable
    for (const x of [from, to]) if (!out.some((o) => o.value === x)) out.push({ value: x, label: longMonth(`${x}-01`, lang) })
    return out.sort((a, b) => a.value.localeCompare(b.value))
  }, [month, lang, from, to])
  return (
    <Modal title={t('roadmap.period.fixedTitle')} onClose={onClose} width={440}>
      <form className="rm-period-form" onSubmit={(e) => { e.preventDefault(); onApply(from, to) }}>
        <div className="rm-period-range">
          <Field label={t('roadmap.period.from')}>
            <Select ariaLabel={t('roadmap.period.from')} value={from} options={months} searchable={false} onChange={(v) => { setFrom(v); if (v > to) setTo(v) }} />
          </Field>
          <Field label={t('roadmap.period.to')}>
            <Select ariaLabel={t('roadmap.period.to')} value={to} options={months} searchable={false} onChange={(v) => { setTo(v); if (v < from) setFrom(v) }} />
          </Field>
        </div>
        <p className="muted small">{t('roadmap.period.hint')}</p>
        <div className="row-end">
          <button type="button" className="btn btn-ghost" onClick={onClose}>{t('app.cancel')}</button>
          <button className="btn btn-primary">{t('roadmap.period.apply')}</button>
        </div>
      </form>
    </Modal>
  )
}
