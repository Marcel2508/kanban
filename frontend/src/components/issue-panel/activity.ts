// Human-readable text for activity (history) entries.

import type { Activity } from '../../api'
import { linkActivityText } from '../../features/links/activity'
import { formatDate, type Lang, type T, type TKey } from '../../i18n'

type ActivityLike = Pick<Activity, 'action' | 'field' | 'old_value' | 'new_value'>

/** Sentence fragment after the actor's name, e.g. "changed the status from “To do” to “Done”". */
export function activityText(t: T, a: ActivityLike, lang: Lang = 'en'): string {
  const linkText = linkActivityText(t, a)
  if (linkText) return linkText
  const v = a.new_value || a.old_value
  switch (a.action) {
    case 'created':
    case 'commented':
      return t(`act.${a.action}`)
    case 'imported':
    case 'cloned':
    case 'attached':
    case 'detached':
    case 'attachment_external':
    case 'attachment_internal':
    case 'subtask_added':
    case 'subtask_deleted':
      return t(`act.${a.action}`, { v })
    case 'updated': {
      if (a.field === 'start_after_release') return t(a.new_value ? 'act.startAfterReleaseOn' : 'act.startAfterReleaseOff')
      const f = t(`field.${a.field}` as TKey)
      const isDate = a.field === 'start_date' || a.field === 'target_date'
      const tr = (x: string) => (a.field === 'priority' && x ? t(`prio.${x}` as TKey) : isDate && x ? formatDate(x, lang) : x)
      const o = tr(a.old_value)
      const n = tr(a.new_value)
      if (a.field === 'description' || (!o && !n)) return t('act.updated', { f })
      if (o && n) return t('act.updatedFromTo', { f, o, n })
      if (n) return t('act.updatedTo', { f, n })
      return t('act.cleared', { f, o })
    }
  }
  return a.action
}
