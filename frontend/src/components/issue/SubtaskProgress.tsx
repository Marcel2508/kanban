import { useT } from '../../i18n'
import { IconSub } from '../ui'

/** "↳ ▬▬── 2/3" — renders nothing without subtasks. */
export function SubtaskProgress({ done, total }: { done: number; total: number }) {
  const t = useT()
  if (total === 0) return null
  return (
    <span className={`mini-progress ${done === total ? 'complete' : ''}`} title={t('backlog.subtasks', { d: done, n: total })}>
      <IconSub />
      <span className="bar"><span style={{ width: `${(done / total) * 100}%` }} /></span>
      {done}/{total}
    </span>
  )
}
