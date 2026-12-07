// Mobile roadmap: a list of epic cards grouped by the month of their target date (no dragging).

import type { IssueType } from '../../api'
import { TypeIcon } from '../../components/issue/Types'
import { useLang, useT } from '../../i18n'
import { datesOf, isScheduled, monthGroups, type EpicRow } from './model'
import { EpicStatus, MiniProgress } from './parts'
import { longMonth, period } from './scale'

export function RoadmapList({ rows, epicType, progress, emptyText, onOpen }: {
  rows: EpicRow[]
  epicType: IssueType
  /** shows each epic's progress */
  progress: boolean
  emptyText: string
  onOpen: (key: string) => void
}) {
  const t = useT()
  const lang = useLang()
  const groups = monthGroups(rows)
  if (groups.length === 0) return <p className="muted rm-list-empty">{emptyText}</p>
  return (
    <div className={`rm-list lc-${epicType.color}`}>
      {groups.map((g) => (
        <section key={g.open ? 'open' : g.month ?? 'none'} className="rm-group">
          <h3>{g.open ? t('roadmap.running') : g.month ? longMonth(g.month, lang) : t('roadmap.noTarget')}</h3>
          {g.rows.map((r) => (
            <button key={r.epic.id} type="button" className={`rm-card ${r.done ? 'done' : ''}`} onClick={() => onOpen(r.epic.key)}>
              <span className="rm-card-top">
                <TypeIcon type={epicType} />
                <span className="t">{r.epic.title}</span>
                <span className="issue-key">{r.epic.key}</span>
              </span>
              {isScheduled(r) && <span className="rm-card-period">{period(datesOf(r), lang)}</span>}
              {progress && <MiniProgress row={r} wide />}
              <span className="rm-card-meta">
                <EpicStatus row={r} />
                {r.version && <span className="rm-card-version">◆ {r.version.name}</span>}
              </span>
            </button>
          ))}
        </section>
      ))}
    </div>
  )
}
