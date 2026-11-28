import type { Estimation, Sprint } from '../../api'
import { formatDate, useLang, useT } from '../../i18n'
import { daysUntil } from '../../lib/dates'
import { estimateUnit, fmtNum } from '../../lib/estimates'
import { IconCalendar, IconGauge, IconTarget } from '../ui'

/** Goal, end date with days left, issue progress bar and estimate progress of a sprint. */
export function SprintMeta({ sprint, done, total, estDone = 0, estTotal = 0, estimation = 'none' }: {
  sprint: Sprint
  done: number
  total: number
  estDone?: number
  estTotal?: number
  estimation?: Estimation
}) {
  const t = useT()
  const lang = useLang()
  const days = sprint.end_date ? daysUntil(sprint.end_date) : null
  return (
    <div className="sprint-meta">
      {sprint.goal && <span className="meta-item meta-goal" title={sprint.goal}><IconTarget /><span className="meta-goal-text">{sprint.goal}</span></span>}
      {sprint.end_date && (
        <span className={`meta-item ${days !== null && days < 0 ? 'overdue' : ''}`} title={`${formatDate(sprint.start_date, lang)} – ${formatDate(sprint.end_date, lang)}`}>
          <IconCalendar />
          {formatDate(sprint.end_date, lang)}
          {days !== null && <span className="muted">· {days < 0 ? (days === -1 ? t('board.overdueOne') : t('board.overdue', { n: -days })) : days === 0 ? t('board.lastDay') : t('board.daysLeft', { n: days + 1 })}</span>}
        </span>
      )}
      {total > 0 && (
        <span className="progress-line meta-item">
          <span className="bar"><span style={{ width: `${(done / total) * 100}%` }} /></span>
          <span className="muted">{t('board.progress', { d: done, n: total })}</span>
        </span>
      )}
      {estimation !== 'none' && estTotal > 0 && (
        <span className="meta-item" title={t('est.sum')}>
          <IconGauge />
          <span className="muted">{t('est.progress', { d: fmtNum(estDone), n: fmtNum(estTotal), u: estimateUnit(estimation) })}</span>
        </span>
      )}
    </div>
  )
}
