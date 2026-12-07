import type { Issue, IssueType, Label, Lane, Member, Version } from '../../api'
import { useMeData } from '../../hooks'
import { useT } from '../../i18n'
import { emptyFilter, isFiltered, showsEpics, toggleEpics, type Filter } from '../../lib/filters'
import { memberName } from '../../lib/format'
import { Picker } from '../Picker'
import { Avatar, IconChevronDown, IconFilter, IconSearch, IconTag, PriorityIcon, StatusDot } from '../ui'
import { sortVersions } from './IssueFields'
import { LabelDot } from './Labels'
import { TypeIcon } from './Types'
import { priorityOptions, statusOptions } from './options'
import { laneTone } from '../../lib/lanes'

/** How many member avatars are offered as one-click assignee filters. */
const MAX_AVATARS = 7

/**
 * Text search, avatar quick filters and assignee/priority/version/"more" pickers above board and
 * backlog. With `lanes` (backlog) there is also a status filter, which can show done issues.
 */
export function FilterBar({ filter, onChange, members, versions = [], labels = [], types = [], epics = [], canShowEpics = true, epicsByDefault = false, lanes, shown, total }: {
  filter: Filter
  onChange: (f: Filter) => void
  members: Member[]
  versions?: Version[]
  labels?: Label[]
  types?: IssueType[]
  /** the project's epics (epic filter); with an epic type, "more" can also show the epics themselves */
  epics?: Issue[]
  /** offer "Show epics" (not on a sprint board: epics are never in a sprint) */
  canShowEpics?: boolean
  /** epics are listed unless the filter says otherwise (support boards) */
  epicsByDefault?: boolean
  /** shows the status filter (backlog; on the board the lanes are the status) */
  lanes?: Lane[]
  shown: number
  total: number
}) {
  const t = useT()
  const me = useMeData()
  const version = filter.version ?? 'all'
  const assigneeLabel =
    filter.assignee === 'all' ? `${t('filter.assignee')}: ${t('filter.all')}`
      : filter.assignee === 'me' ? t('filter.me')
        : filter.assignee === 'none' ? t('filter.unassigned')
          : memberName(members, Number(filter.assignee)) || t('filter.assignee')
  const versionLabel =
    version === 'all' ? `${t('filter.version')}: ${t('filter.all')}`
      : version === 'none' ? t('version.none')
        : versions.find((v) => String(v.id) === version)?.name ?? t('filter.version')
  const label = filter.label ?? 'all'
  const labelSel = labels.find((l) => String(l.id) === label)
  const labelLabel = label === 'all' ? `${t('filter.label')}: ${t('filter.all')}` : label === 'none' ? t('label.none') : labelSel?.name ?? t('filter.label')
  const type = filter.type ?? 'all'
  const typeSel = types.find((x) => String(x.id) === type)
  const typeLabel = type === 'all' ? `${t('filter.type')}: ${t('filter.all')}` : type === 'none' ? t('type.none') : typeSel?.name ?? t('filter.type')
  const status = filter.status ?? 'open'
  const statusLane = lanes?.find((l) => String(l.id) === status)
  const statusLabel =
    status === 'open' ? `${t('filter.status')}: ${t('filter.statusOpen')}`
      : status === 'all' ? t('filter.statusAll')
        : status === 'done' ? t('filter.statusDone')
          : statusLane?.name ?? t('filter.status')
  const more = filter.more ?? 'all'
  const moreLabel = more === 'blocked' ? t('filter.blocked') : more === 'unestimated' ? t('filter.unestimated') : t('filter.more')
  const epicType = types.find((x) => x.is_epic)
  const epic = filter.epic ?? 'all'
  const epicSel = epics.find((e) => String(e.id) === epic)
  const epicLabel = epic === 'all' ? `${t('issue.epic')}: ${t('filter.all')}` : epic === 'none' ? t('epic.filterNone') : epicSel?.title ?? t('issue.epic')
  const active = members.filter((m) => m.is_active)
  const toggleAssignee = (id: number) => onChange({ ...filter, assignee: filter.assignee === String(id) ? 'all' : String(id) })

  return (
    <div className="filter-bar" role="search">
      <label className="filter-search">
        <IconSearch />
        <input
          className="input"
          data-filter-input
          placeholder={t('filter.search')}
          value={filter.text}
          onChange={(e) => onChange({ ...filter, text: e.target.value })}
          onKeyDown={(e) => { if (e.key === 'Escape') { onChange({ ...filter, text: '' }); (e.target as HTMLInputElement).blur() } }}
          aria-label={t('filter.search')}
        />
        <kbd>/</kbd>
      </label>
      {/* own row on phones (scrolls sideways); `display: contents` on desktop */}
      <div className="filter-pills">
        {active.length > 1 && (
          <div className="avatar-filter">
            {active.slice(0, MAX_AVATARS).map((m) => (
              <button
                key={m.user_id}
                className={`avatar-btn ${filter.assignee === String(m.user_id) ? 'on' : ''}`}
                onClick={() => toggleAssignee(m.user_id)}
                title={m.name}
                aria-label={m.name}
                aria-pressed={filter.assignee === String(m.user_id)}
              >
                <Avatar id={m.user_id} name={m.name} size={26} />
              </button>
            ))}
          </div>
        )}
        <Picker
          className={`pill ${filter.assignee !== 'all' ? 'active' : ''}`}
          ariaLabel={t('filter.assignee')}
          searchable={members.length > 6}
          value={filter.assignee}
          onChange={(v) => onChange({ ...filter, assignee: v })}
          options={[
            { value: 'all', label: t('filter.all') },
            { value: 'me', label: t('filter.me'), icon: <Avatar id={me.user.id} name={me.user.name} size={20} /> },
            { value: 'none', label: t('filter.unassigned'), icon: <Avatar size={20} /> },
            ...members.map((m) => ({ value: String(m.user_id), label: m.name, icon: <Avatar id={m.user_id} name={m.name} size={20} /> })),
          ]}
        >
          <span className="label">{assigneeLabel}</span><span className="caret"><IconChevronDown /></span>
        </Picker>
        {types.length > 0 && (
          <Picker
            className={`pill ${type !== 'all' ? 'active' : ''}`}
            ariaLabel={t('filter.type')}
            value={type}
            onChange={(v) => onChange({ ...filter, type: v })}
            options={[
              { value: 'all', label: t('filter.all') },
              { value: 'none', label: t('type.none') },
              ...types.map((x) => ({ value: String(x.id), label: x.name, icon: <TypeIcon type={x} /> })),
            ]}
          >
            {typeSel && <TypeIcon type={typeSel} />}
            <span className="label">{typeLabel}</span>
            <span className="caret"><IconChevronDown /></span>
          </Picker>
        )}
        <Picker
          className={`pill ${filter.priority !== 'all' ? 'active' : ''}`}
          ariaLabel={t('filter.priority')}
          value={filter.priority}
          onChange={(v) => onChange({ ...filter, priority: v as Filter['priority'] })}
          options={[{ value: 'all', label: t('filter.all') }, ...priorityOptions(t)]}
        >
          {filter.priority !== 'all' && <PriorityIcon p={filter.priority} />}
          <span className="label">{filter.priority === 'all' ? `${t('filter.priority')}: ${t('filter.all')}` : t(`prio.${filter.priority}`)}</span>
          <span className="caret"><IconChevronDown /></span>
        </Picker>
        {versions.length > 0 && (
          <Picker
            className={`pill ${version !== 'all' ? 'active' : ''}`}
            ariaLabel={t('filter.version')}
            searchable={versions.length > 6}
            value={version}
            onChange={(v) => onChange({ ...filter, version: v })}
            options={[
              { value: 'all', label: t('filter.all') },
              { value: 'none', label: t('version.none') },
              ...sortVersions(versions).map((v) => ({ value: String(v.id), label: v.name, dim: v.released, hint: v.released ? t('version.released') : undefined, icon: <IconTag /> })),
            ]}
          >
            <IconTag />
            <span className="label">{versionLabel}</span>
            <span className="caret"><IconChevronDown /></span>
          </Picker>
        )}
        {labels.length > 0 && (
          <Picker
            className={`pill ${label !== 'all' ? 'active' : ''}`}
            ariaLabel={t('filter.label')}
            searchable={labels.length > 6}
            value={label}
            onChange={(v) => onChange({ ...filter, label: v })}
            options={[
              { value: 'all', label: t('filter.all') },
              { value: 'none', label: t('label.none') },
              ...labels.map((l) => ({ value: String(l.id), label: l.name, icon: <LabelDot color={l.color} /> })),
            ]}
          >
            {labelSel && <LabelDot color={labelSel.color} />}
            <span className="label">{labelLabel}</span>
            <span className="caret"><IconChevronDown /></span>
          </Picker>
        )}
        {lanes && (
          <Picker
            className={`pill ${status !== 'open' ? 'active' : ''}`}
            ariaLabel={t('filter.status')}
            value={status}
            onChange={(v) => onChange({ ...filter, status: v })}
            options={[
              { value: 'open', label: t('filter.statusOpen'), hint: t('filter.statusOpenHint') },
              { value: 'all', label: t('filter.statusAll') },
              { value: 'done', label: t('filter.statusDone') },
              ...statusOptions(lanes),
            ]}
          >
            {statusLane && <StatusDot tone={laneTone(statusLane, lanes!)} />}
            <span className="label">{statusLabel}</span>
            <span className="caret"><IconChevronDown /></span>
          </Picker>
        )}
        {epicType && epics.length > 0 && (
          <Picker
            className={`pill ${epic !== 'all' ? 'active' : ''}`}
            ariaLabel={t('issue.epic')}
            searchable={epics.length > 6}
            value={epic}
            onChange={(v) => onChange({ ...filter, epic: v })}
            options={[
              { value: 'all', label: t('filter.all') },
              { value: 'none', label: t('epic.filterNone') },
              ...epics.map((e) => ({ value: String(e.id), label: e.title, hint: e.key, keywords: e.key, icon: <TypeIcon type={epicType} /> })),
            ]}
          >
            <TypeIcon type={epicType} />
            <span className="label">{epicLabel}</span>
            <span className="caret"><IconChevronDown /></span>
          </Picker>
        )}
        <Picker
          className={`pill ${more !== 'all' || filter.showEpics !== undefined ? 'active' : ''}`}
          ariaLabel={t('filter.more')}
          value={more}
          onChange={(v) => onChange(v === 'epics' ? toggleEpics(filter, epicsByDefault) : { ...filter, more: v as Filter['more'] })}
          options={[
            { value: 'all', label: t('filter.all') },
            { value: 'blocked', label: t('filter.blocked') },
            { value: 'unestimated', label: t('filter.unestimated') },
            // a toggle next to the single choice above: shows or hides the epics (shown by default on support boards)
            ...(epicType && canShowEpics ? [{ value: 'epics', label: t('epic.show'), hint: showsEpics(filter, epicsByDefault) ? '✓' : undefined, icon: <TypeIcon type={epicType} /> }] : []),
          ]}
        >
          <IconFilter />
          <span className="label">{moreLabel}</span>
          <span className="caret"><IconChevronDown /></span>
        </Picker>
        {isFiltered(filter) && (
          <>
            <span className="filter-count">{t('filter.count', { n: shown, t: total })}</span>
            <button className="btn btn-ghost btn-sm" onClick={() => onChange(emptyFilter)}>{t('filter.reset')}</button>
          </>
        )}
      </div>
    </div>
  )
}
