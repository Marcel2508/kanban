import type { Sprint } from '../../api'
import type { T } from '../../i18n'
import { confirmDialog } from '../Dialog'

/** The running sprint an issue would join by moving from `from` to `to`, or null (no change, or not active). */
export function joinsActiveSprint(sprints: Sprint[], from: number | null | undefined, to: number | null | undefined): Sprint | null {
  if (to == null || to === from) return null
  const s = sprints.find((x) => x.id === to)
  return s?.state === 'active' ? s : null
}

/** Asks before an issue is added to a sprint that has already started (changes its scope). */
export function confirmJoinActiveSprint(t: T, sprint: Sprint): Promise<boolean> {
  return confirmDialog({
    title: t('backlog.joinActiveTitle'),
    message: t('backlog.joinActiveMessage', { s: sprint.name }),
    confirmLabel: t('backlog.joinActiveConfirm'),
  })
}
