import { useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { errorText, useT, type TKey } from '../../i18n'
import { confirmDialog } from '../../components/Dialog'
import { SaveBar, SettingsRow, SettingsSection, useSettingsForm } from '../../components/Settings'
import { ListSkeleton, toast } from '../../components/ui'
import { qk } from '../../api'
import { applyAccent, deleteLogo, saveTheme, uploadLogo, useTheme, type Theme } from './api'
import { darkTokens, DEFAULT_ACCENT, isHex, lightTokens, type AccentTokens } from './color'
import { DefaultMark } from './Brand'
import './theme.css'

const PRESETS: { color: string; name: TKey }[] = [
  { color: '#2563eb', name: 'theme.c.blue' },
  { color: '#0891b2', name: 'theme.c.cyan' },
  { color: '#0d9488', name: 'theme.c.teal' },
  { color: '#16a34a', name: 'theme.c.green' },
  { color: '#ca8a04', name: 'theme.c.amber' },
  { color: '#ea580c', name: 'theme.c.orange' },
  { color: '#dc2626', name: 'theme.c.red' },
  { color: '#db2777', name: 'theme.c.pink' },
  { color: '#7c3aed', name: 'theme.c.violet' },
  { color: '#475569', name: 'theme.c.slate' },
]

export default function AppearanceSettings() {
  const t = useT()
  const qc = useQueryClient()
  const theme = useTheme()
  const data = theme.data
  const form = useSettingsForm({ app_name: data?.app_name ?? '', accent: data?.accent ?? '' })
  const [saving, setSaving] = useState(false)
  const [hexText, setHexText] = useState(form.draft.accent)
  const fileRef = useRef<HTMLInputElement>(null)

  useEffect(() => setHexText(form.draft.accent), [form.draft.accent])

  // Live preview of the accent while editing; restore the saved theme when leaving.
  useEffect(() => { applyAccent(form.draft.accent) }, [form.draft.accent])
  const savedAccent = data?.accent ?? ''
  useEffect(() => () => applyAccent(savedAccent), [savedAccent])

  if (!data) return <ListSkeleton />

  const stored = (th: Theme) => {
    qc.setQueryData(qk.theme, th)
    qc.invalidateQueries({ queryKey: qk.me })
  }

  const save = async () => {
    setSaving(true)
    try {
      stored(await saveTheme({ app_name: form.draft.app_name.trim(), accent: form.draft.accent }))
      toast(t('theme.saved'))
    } catch (e) {
      toast(errorText(t, e), 'err')
    } finally {
      setSaving(false)
    }
  }

  const onLogo = async (file: File | undefined) => {
    if (!file) return
    if (file.size > 1024 * 1024) { toast(t('err.too_large') + ' (max. 1 MB)', 'err'); return }
    try {
      stored(await uploadLogo(file))
      toast(t('theme.logoSaved'))
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
  }

  const removeLogo = async () => {
    try {
      stored(await deleteLogo())
      toast(t('theme.logoRemoved'))
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
  }

  const resetAll = async () => {
    const ok = await confirmDialog({ title: t('theme.reset'), message: t('theme.resetConfirm'), confirmLabel: t('theme.reset'), danger: true })
    if (!ok) return
    try {
      let th = await saveTheme({ app_name: '', accent: '' })
      if (th.logo_url) th = await deleteLogo()
      stored(th)
      toast(t('theme.resetDone'))
    } catch (e) {
      toast(errorText(t, e), 'err')
    }
  }

  const accent = form.draft.accent
  const effective = accent || DEFAULT_ACCENT
  const isDefaultLook = !data.accent && !data.logo_url && data.app_name === data.default_app_name

  return (
    <>
      <SettingsSection
        title={t('theme.title')}
        description={t('theme.desc')}
        actions={!isDefaultLook && <button className="btn btn-sm btn-ghost" onClick={resetAll}>{t('theme.reset')}</button>}
      >
        <SettingsRow label={t('theme.appName')} hint={t('theme.appNameHint')} htmlFor="theme-name">
          <input
            id="theme-name"
            className="input"
            maxLength={40}
            value={form.draft.app_name}
            placeholder={data.default_app_name}
            onChange={(e) => form.set('app_name', e.target.value)}
          />
        </SettingsRow>

        <SettingsRow label={t('theme.accent')} hint={t('theme.accentHint')} align="start">
          <div className="swatches" role="radiogroup" aria-label={t('theme.accent')}>
            <button
              type="button"
              role="radio"
              aria-checked={accent === ''}
              className={`swatch swatch-default ${accent === '' ? 'on' : ''}`}
              title={t('theme.c.default')}
              onClick={() => form.set('accent', '')}
            />
            {PRESETS.map((p) => (
              <button
                key={p.color}
                type="button"
                role="radio"
                aria-checked={accent === p.color}
                className={`swatch ${accent === p.color ? 'on' : ''}`}
                style={{ background: p.color }}
                title={t(p.name)}
                onClick={() => form.set('accent', p.color)}
              />
            ))}
            <span className="color-custom">
              <input
                type="color"
                aria-label={t('theme.custom')}
                value={effective}
                onChange={(e) => form.set('accent', e.target.value.toLowerCase())}
              />
              <input
                className="input input-sm"
                aria-label={t('theme.hex')}
                value={hexText}
                placeholder={DEFAULT_ACCENT}
                maxLength={7}
                onChange={(e) => {
                  const v = e.target.value.trim()
                  setHexText(v)
                  if (isHex(v)) form.set('accent', v.toLowerCase())
                  if (v === '') form.set('accent', '')
                }}
              />
            </span>
          </div>
        </SettingsRow>

        <SettingsRow label={t('theme.preview')} align="start">
          <div className="theme-preview">
            <PreviewPane label={t('theme.light')} tokens={lightTokens(effective)} bg="#ffffff" page="#f7f7f9" text="#16181d" muted="#727a88" border="#e3e5ea" />
            <PreviewPane label={t('theme.dark')} tokens={darkTokens(effective)} bg="#17181d" page="#0f1014" text="#e9eaee" muted="#868c99" border="#25272e" />
          </div>
        </SettingsRow>

        <SettingsRow label={t('theme.logo')} hint={t('theme.logoHint')} align="start">
          <div className="logo-row">
            <div className="logo-box">{data.logo_url ? <img src={data.logo_url} alt={t('theme.logo')} /> : <DefaultMark size={40} />}</div>
            <div className="logo-actions">
              <button type="button" className="btn btn-sm" onClick={() => fileRef.current?.click()}>
                {data.logo_url ? t('theme.replaceLogo') : t('theme.uploadLogo')}
              </button>
              {data.logo_url && <button type="button" className="btn btn-sm btn-ghost" onClick={removeLogo}>{t('theme.removeLogo')}</button>}
              <input
                ref={fileRef}
                type="file"
                hidden
                accept="image/png,image/jpeg,image/webp"
                onChange={(e) => { onLogo(e.target.files?.[0]); e.target.value = '' }}
              />
            </div>
          </div>
        </SettingsRow>
      </SettingsSection>

      <SaveBar dirty={form.dirty} saving={saving} onSave={save} onDiscard={form.reset} />
    </>
  )
}

function PreviewPane({ label, tokens, bg, page, text, muted, border }: {
  label: string
  tokens: AccentTokens
  bg: string
  page: string
  text: string
  muted: string
  border: string
}) {
  const t = useT()
  return (
    <div className="theme-preview-pane" style={{ background: page, color: text, borderColor: border }}>
      <div className="pv-head" style={{ color: muted }}>{label}</div>
      <div className="pv-nav" style={{ background: bg, color: text, boxShadow: `0 0 0 1px ${border}` }}>
        <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke={tokens.accent} strokeWidth="1.6" aria-hidden><rect x="2" y="2.5" width="3.5" height="11" rx="1" /><rect x="6.75" y="2.5" width="3.5" height="7.5" rx="1" /></svg>
        {t('nav.board')}
      </div>
      <div className="pv-row">
        <span className="pv-btn" style={{ background: tokens.accent, color: tokens.on }}>{t('issue.new')}</span>
        <span className="pv-badge" style={{ background: tokens.soft, color: tokens.text }}>{t('backlog.active')}</span>
        <span className="pv-link" style={{ color: tokens.text }}>{t('theme.pvLink')}</span>
      </div>
    </div>
  )
}
