import type { Activity } from '../../api'
import type { T, TKey } from '../../i18n'

/** Text for link activities (link_added / link_removed / link_changed); null for other actions. */
export function linkActivityText(t: T, a: Pick<Activity, 'action' | 'field' | 'old_value' | 'new_value'>): string | null {
  if (a.action === 'link_changed') {
    // field: the new type, old_value: the old one (both from this issue's side), new_value: the other issue
    const kind = (k: string) => t(`links.kind.${k}` as TKey)
    return t('act.link_changed', { v: a.new_value, from: kind(a.old_value), to: kind(a.field) })
  }
  if (a.action !== 'link_added' && a.action !== 'link_removed') return null
  const f = t(`links.kind.${a.field}` as TKey)
  return t(`act.${a.action}` as TKey, { f, v: a.new_value || a.old_value })
}
