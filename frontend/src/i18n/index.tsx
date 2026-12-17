import { createContext, useContext, useMemo, type ReactNode } from 'react'
import { accountI18n } from '../features/account/i18n'
import { attachmentsI18n } from '../features/attachments/i18n'
import { editorI18n } from '../features/editor/i18n'
import { gitlabI18n } from '../features/gitlab/i18n'
import { issueMenuI18n } from '../features/issue-menu/i18n'
import { linksI18n } from '../features/links/i18n'
import { notificationsI18n } from '../features/notifications/i18n'
import { panelDropI18n } from '../features/panel-drop/i18n'
import { oidcI18n } from '../features/oidc/i18n'
import { portalI18n } from '../features/portal/i18n'
import { roadmapI18n } from '../features/roadmap/i18n'
import { settingsI18n } from '../features/settings/i18n'
import { supportI18n } from '../features/support/i18n'
import { themeI18n } from '../features/theme/i18n'
import { transferI18n } from '../features/transfer/i18n'
import type { Lang } from '../api/types'
import { de as baseDe } from './de'
import { en as baseEn } from './en'

// Feature translations live next to each feature (src/features/*/i18n.ts).
const de = { ...baseDe, ...linksI18n.de, ...notificationsI18n.de, ...gitlabI18n.de, ...oidcI18n.de, ...editorI18n.de, ...themeI18n.de, ...settingsI18n.de, ...attachmentsI18n.de, ...roadmapI18n.de, ...transferI18n.de, ...portalI18n.de, ...supportI18n.de, ...accountI18n.de, ...panelDropI18n.de, ...issueMenuI18n.de }
type Dict = typeof de
export type TKey = keyof Dict
const en: Dict = { ...baseEn, ...linksI18n.en, ...notificationsI18n.en, ...gitlabI18n.en, ...oidcI18n.en, ...editorI18n.en, ...themeI18n.en, ...settingsI18n.en, ...attachmentsI18n.en, ...roadmapI18n.en, ...transferI18n.en, ...portalI18n.en, ...supportI18n.en, ...accountI18n.en, ...panelDropI18n.en, ...issueMenuI18n.en }

const dicts: Record<Lang, Dict> = { de, en }
export type { Lang }

export type T = (key: TKey, vars?: Record<string, string | number>) => string

export function makeT(lang: Lang): T {
  const d = dicts[lang] ?? de
  return (key, vars) => {
    let s: string = d[key] ?? key
    if (vars) for (const [k, v] of Object.entries(vars)) s = s.replaceAll(`{${k}}`, String(v))
    return s
  }
}

const Ctx = createContext<{ t: T; lang: Lang }>({ t: makeT('de'), lang: 'de' })

export function I18nProvider({ lang, children }: { lang: Lang; children: ReactNode }) {
  // Memoised so consumers only re-render when the language actually changes.
  const value = useMemo(() => ({ t: makeT(lang), lang }), [lang])
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>
}

export const useT = () => useContext(Ctx).t
export const useLang = () => useContext(Ctx).lang

export { deviceLang, setDeviceLang, useDeviceLang } from './deviceLang'

/** Translate an ApiError (or anything thrown) into a user-facing message. */
export function errorText(t: T, e: unknown): string {
  const err = e as { code?: string; message?: string }
  const key = ('err.' + (err?.code ?? '')) as TKey
  if (err?.code && key in de) return t(key, { m: err.message ?? '' })
  return t('err.generic', { m: err?.message ?? String(e) })
}

export function formatDate(iso: string | null | undefined, lang: Lang, withTime = false): string {
  if (!iso) return ''
  const d = new Date(iso.length === 10 ? iso + 'T00:00:00' : iso)
  return d.toLocaleString(lang === 'de' ? 'de-DE' : 'en-GB', withTime
    ? { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' }
    : { day: '2-digit', month: '2-digit', year: 'numeric' })
}

export function relativeTime(iso: string, lang: Lang): string {
  const diff = (Date.now() - new Date(iso).getTime()) / 1000
  const rtf = new Intl.RelativeTimeFormat(lang, { numeric: 'auto' })
  if (diff < 60) return rtf.format(-Math.round(diff), 'second')
  if (diff < 3600) return rtf.format(-Math.round(diff / 60), 'minute')
  if (diff < 86400) return rtf.format(-Math.round(diff / 3600), 'hour')
  if (diff < 86400 * 7) return rtf.format(-Math.round(diff / 86400), 'day')
  return formatDate(iso, lang)
}
