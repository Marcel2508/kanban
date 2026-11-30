import type { Issue, IssueType } from '../../api'
import { TypeIcon } from './Types'

/** Small tag naming the epic an issue belongs to (cards, backlog rows). */
export function EpicChip({ epic, type }: { epic: Pick<Issue, 'key' | 'title'> | undefined; type: IssueType | undefined }) {
  if (!epic) return null
  return (
    <span className="epic-chip" title={`${epic.key} · ${epic.title}`}>
      {type && <TypeIcon type={type} title="" />}
      <span className="epic-chip-label">{epic.title}</span>
    </span>
  )
}
