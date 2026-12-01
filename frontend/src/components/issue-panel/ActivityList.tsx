import type { Activity } from '../../api'
import { formatDate, relativeTime, useLang, useT } from '../../i18n'
import { Avatar } from '../ui'
import { activityText } from './activity'

/** History tab. Entries without a user come from automation (GitLab). */
export function ActivityList({ activities }: { activities: Activity[] }) {
  const t = useT()
  const lang = useLang()
  return (
    <ul className="activity">
      {activities.map((a) => (
        <li key={a.id}>
          <Avatar id={a.user_id} name={a.user_name} size={22} />
          <span><strong>{a.user_id == null ? t('act.automation') : a.user_name || '?'}</strong> {activityText(t, a, lang)}</span>
          <span className="muted small" title={formatDate(a.created_at, lang, true)}>{relativeTime(a.created_at, lang)}</span>
        </li>
      ))}
    </ul>
  )
}
