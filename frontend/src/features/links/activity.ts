import type { Activity } from '../../api'
import type { T, TKey } from '../../i18n'

/** Text for link activities (link_added / link_removed); null for other actions. */
export function linkActivityText(t: T, a: Pick<Activity, 'action' | 'field' | 'old_value' | 'new_value'>): string | null {
  if (a.action !== 'link_added' && a.action !== 'link_removed') return null
  const f = t(`links.kind.${a.field}` as TKey)
  return t(`act.${a.action}` as TKey, { f, v: a.new_value || a.old_value })
}
