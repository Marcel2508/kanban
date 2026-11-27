// Option lists for the Picker (status, priority, assignee, sprint).

import { PRIORITIES, type Lane, type Member, type Sprint } from '../../api'
import type { T } from '../../i18n'
import { laneTone } from '../../lib/lanes'
import type { PickerOption } from '../Picker'
import { Avatar, PriorityIcon, StatusDot } from '../ui'

export function statusOptions(lanes: Lane[]): PickerOption[] {
  return lanes.map((l) => ({ value: String(l.id), label: l.name, icon: <StatusDot tone={laneTone(l, lanes)} /> }))
}

export function priorityOptions(t: T): PickerOption[] {
  return PRIORITIES.map((p) => ({ value: p, label: t(`prio.${p}`), icon: <PriorityIcon p={p} /> }))
}

/** Active members (plus the current assignee, even if deactivated); "me" first, then by name. */
export function assigneeOptions(members: Member[], t: T, currentId?: number | null, meId?: number): PickerOption[] {
  const list = members
    .filter((m) => m.is_active || m.user_id === currentId)
    .sort((a, b) => (a.user_id === meId ? -1 : b.user_id === meId ? 1 : a.name.localeCompare(b.name)))
  return [
    { value: '', label: t('issue.unassigned'), icon: <Avatar size={20} /> },
    ...list.map((m) => ({ value: String(m.user_id), label: m.name, hint: '@' + m.username, keywords: m.email, icon: <Avatar id={m.user_id} name={m.name} size={20} /> })),
  ]
}

/** Open sprints (plus `includeId`, e.g. the closed sprint an issue still belongs to). */
export function sprintOptions(sprints: Sprint[], t: T, includeId?: number | null): PickerOption[] {
  return [
    { value: '', label: t('issue.noSprint') },
    ...sprints
      .filter((s) => s.state !== 'closed' || s.id === includeId)
      .map((s) => ({ value: String(s.id), label: s.name, hint: s.state === 'active' ? t('backlog.active') : s.state === 'planned' ? t('backlog.planned') : '' })),
  ]
}
