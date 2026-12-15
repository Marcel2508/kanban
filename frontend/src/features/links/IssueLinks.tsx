import { DragDropContext, Draggable, Droppable, type DraggableProvided, type DraggableStateSnapshot, type DropResult } from '@hello-pangea/dnd'
import { useCallback, useMemo, useRef, useState, type ReactNode } from 'react'
import { Link, useLocation } from 'react-router'
import { withIssue } from '../../lib/issueLink'
import { nextPanelState } from '../../components/layout/panelHistory'
import type { Issue, IssueDetail, ProjectData } from '../../api'
import { useDropZone } from '../panel-drop/panelDrop'
import { takesLink } from '../panel-drop/rules'
import { useInvalidate, useIssuesWithClosed, usePointerDuringDrag, useProjects, useRun } from '../../hooks'
import { IssueRef } from '../../components/issue/IssueRef'
import { projectOfKey } from '../../lib/issueKeys'
import { useT, type TKey } from '../../i18n'
import { laneTone } from '../../lib/lanes'
import { Picker } from '../../components/Picker'
import { IconChevronDown, IconEyeOff, IconPlus, IconX, StatusDot, toast } from '../../components/ui'
import { createLink, deleteLink, LINK_KINDS, type LinkKind } from './api'
import { IconLock } from './BlockedBadge'
import { computeBlocked, groupAt, linkDrop, linksOf, useLinkCandidates, useProjectLinks, useRetypeLink, type LinkEntry } from './hooks'
import './links.css'

/** The message after a link got its kind: a card dropped on a group (beside them: relates) or a link moved to one. */
const DROP_TOAST: Record<LinkKind, TKey> = {
  blocks: 'drop.link.blocks',
  blocked_by: 'drop.link.blocked_by',
  duplicates: 'drop.link.duplicates',
  duplicated_by: 'drop.link.duplicated_by',
  relates: 'drop.link.relates',
}

/**
 * Links section in the issue panel (blocks / blocked by / duplicates / relates), also to issues of other
 * projects the user can see: the link brings their title and status along (`foreign`). A card dragged here
 * from the board or backlog gets the link type of the group it is let go on, else "relates".
 */
export default function IssueLinks({ issue, data, canEdit }: { issue: IssueDetail; data: ProjectData; canEdit: boolean }) {
  const t = useT()
  const location = useLocation()
  const run = useRun()
  const invalidate = useInvalidate()
  const projectKey = issue.project_key
  const links = useProjectLinks(projectKey)
  // With closed sprints: a link to a finished issue (e.g. an imported epic's children) still needs its title and status.
  const issues = useIssuesWithClosed(projectKey)
  const [adding, setAdding] = useState(false)
  const [kind, setKind] = useState<LinkKind>('relates')
  const [dragFrom, setDragFrom] = useState<LinkKind | null>(null)
  // The group a dragged link goes to is the one under the pointer (the drag library would go by the row's
  // box and grow the group it is over, so going back to the start would still land in it).
  const list = useRef<HTMLDivElement>(null)
  const locate = useCallback((x: number, y: number) => groupAt(list.current, x, y), [])
  const pointer = usePointerDuringDrag(locate, null)
  const target = pointer.value !== dragFrom ? pointer.value : null
  const retype = useRetypeLink(projectKey, issue)
  const projects = useProjects()
  const candidateIssues = useLinkCandidates(projectKey, projects.data, adding)

  const byId = useMemo(() => new Map((issues.data ?? []).map((i) => [i.id, i])), [issues.data])
  const entries = useMemo(() => linksOf(links.data ?? [], issue.id), [links.data, issue.id])
  const blockedBy = useMemo(
    () => computeBlocked(links.data ?? [], issues.data ?? [], data.lanes).get(issue.id) ?? [],
    [links.data, issues.data, data.lanes, issue.id],
  )
  // Both ends show the link (and the activity entry), so refresh both issues (and the other project's
  // links); an issue the user cannot see has nothing cached to refresh.
  const refresh = (otherKey: string, hidden?: boolean) => {
    invalidate.issueChanged(projectKey, issue.key)
    if (hidden) return
    invalidate.issue(otherKey)
    const otherProject = projectOfKey(otherKey)
    if (otherProject !== projectKey) invalidate.issues(otherProject)
  }

  const ref = useRef<HTMLDivElement>(null)
  const linkDropped = async (d: Issue, k: LinkKind = 'relates') => {
    if (!(await run(() => createLink(issue.key, d.key, k))).ok) return
    toast(t(DROP_TOAST[k], { key: issue.key, other: d.key }))
    refresh(d.key)
  }
  const takes = (d: Issue) => takesLink(issue, d, entries.map((e) => e.otherId))
  const drop = useDropZone(ref, canEdit && !!links.data, takes, linkDropped)

  if (!links.data || (entries.length === 0 && !canEdit)) return null

  const create = async (otherKey: string) => {
    if (!(await run(() => createLink(issue.key, otherKey, kind))).ok) return
    setAdding(false)
    refresh(otherKey)
  }

  const remove = async (id: number, otherKey: string, hidden?: boolean) => {
    if ((await run(() => deleteLink(id))).ok) refresh(otherKey, hidden)
  }

  /** One link (draggable to another group by members; a hidden issue's link stays where it is). */
  const linkRow = (e: LinkEntry, p: DraggableProvided, snap: DraggableStateSnapshot) => {
    const f = e.foreign
    let content
    if (f?.hidden) {
      // a project the user cannot see: its key and whether it is done, nothing to open
      content = (
        <span className="link-hidden" title={t('links.hiddenHint')}>
          <IconEyeOff size={14} />
          <span className="issue-key">{e.otherKey}</span>
          <span className="link-title">{t('links.noAccess')}</span>
          <span className="link-status">{t(f.done ? 'links.hiddenDone' : 'links.hiddenOpen')}</span>
        </span>
      )
    } else {
      const other = byId.get(e.otherId)
      const lane = !f && other ? data.lanes.find((l) => l.id === other.lane_id) : undefined
      const status = f ? f.status : lane?.name
      const tone = f ? f.status_tone : lane ? laneTone(lane, data.lanes) : undefined
      const body = (
        <>
          {tone && <span title={status}><StatusDot tone={tone} /></span>}
          <span className="issue-key">{e.otherKey}</span>
          <span className={`link-title ${(f ? f.done : lane?.is_done) ? 'done' : ''}`}>{f ? f.title : other?.title ?? ''}</span>
          {f && <span className="link-project">{f.project_name}</span>}
          {status && <span className="link-status">{status}</span>}
        </>
      )
      content = f
        ? <IssueRef issueKey={e.otherKey} className="link-open">{body}</IssueRef> // another project: like a search hit
        : <Link to={withIssue(location.search, e.otherKey)} state={nextPanelState(location.state)}>{body}</Link>
    }
    return (
      <div
        ref={p.innerRef}
        {...p.draggableProps}
        // let go over another group: no flight back to where it came from, it shows up there
        style={snap.isDropAnimating && target ? { ...p.draggableProps.style, transitionDuration: '0.001s' } : p.draggableProps.style}
        {...p.dragHandleProps}
        className={`link-row ${f?.hidden ? 'is-hidden' : ''} ${snap.isDragging ? 'dragging' : ''}`}
      >
        {content}
        {canEdit && (
          <button className="icon-btn" title={t('links.remove')} aria-label={t('links.remove')} onClick={() => remove(e.id, e.otherKey, f?.hidden)}>
            <IconX />
          </button>
        )}
      </div>
    )
  }

  // optimistic: the row shows in its new group at once, back where it was if the server refuses
  const moveLink = async (r: DropResult) => {
    const d = linkDrop(entries, r, pointer.current())
    pointer.stop()
    setDragFrom(null)
    if (!d || !(await retype(d.entry.id, d.to))) return
    toast(t(DROP_TOAST[d.to], { key: issue.key, other: d.entry.otherKey }))
    refresh(d.entry.otherKey)
  }

  const kindLabel = (k: LinkKind) => t(`links.kind.${k}` as TKey)
  // this project's issues first (newest first), then the other projects' (key prefixes tell them apart)
  const projectName = new Map((projects.data ?? []).map((p) => [p.key, p.name]))
  const candidates = candidateIssues.issues
    .filter(({ issue: i }) => i.id !== issue.id)
    .sort((a, b) => Number(b.project === projectKey) - Number(a.project === projectKey) || a.project.localeCompare(b.project) || b.issue.number - a.issue.number)
    .map(({ issue: i, project }) => ({
      value: i.key, label: `${i.key} · ${i.title}`, keywords: i.key,
      hint: project === projectKey ? undefined : projectName.get(project),
    }))

  // "no other issues" only once everything is loaded
  const noCandidates = candidates.length === 0 && !candidateIssues.loading

  return (
    <>
      {blockedBy.length > 0 && (
        <div className="links-banner" role="status">
          <IconLock size={14} />
          <span>{t('links.blockedBanner', { keys: blockedBy.join(', ') })}</span>
        </div>
      )}
      <div ref={ref} className={`drop-zone ${drop ? `drop-${drop}` : ''}`}>
      <h3 className="panel-h">
        {t('links.title')} {entries.length > 0 && <span className="count">{entries.length}</span>}
      </h3>
      {entries.length > 0 && (
        // a row dragged onto another group changes the link's type; no group takes it as a place in a
        // list (there is no order inside a group), the pointer decides
        <DragDropContext onDragStart={(d) => { setDragFrom(d.source.droppableId as LinkKind); pointer.start() }} onDragEnd={moveLink}>
          <div ref={list} className="links-list">
            {LINK_KINDS.map((k) => {
              const rows = entries.filter((e) => e.kind === k)
              if (rows.length === 0) return null
              return (
                // let go on the section but beside the groups: the card lands in "relates", so that group lights up
                <LinkGroup key={k} kind={k} enabled={canEdit} takes={takes} onDrop={(d) => linkDropped(d, k)} lit={k === 'relates' && drop === 'over'}>
                  <div className="links-group-label">{kindLabel(k)}</div>
                  <Droppable droppableId={k} isDropDisabled>
                    {(dp) => (
                      <div ref={dp.innerRef} {...dp.droppableProps} className={`links-rows ${target === k ? 'drag-over' : ''}`}>
                        {rows.map((e, index) => (
                          <Draggable key={e.id} draggableId={String(e.id)} index={index} isDragDisabled={!canEdit || !!e.foreign?.hidden}>
                            {(p, snap) => linkRow(e, p, snap)}
                          </Draggable>
                        ))}
                        {dp.placeholder}
                      </div>
                    )}
                  </Droppable>
                </LinkGroup>
              )
            })}
          </div>
        </DragDropContext>
      )}
      {canEdit && !adding && (
        <button className="link-btn links-add-btn" onClick={() => setAdding(true)}>
          <IconPlus /> {t('links.add')}
        </button>
      )}
      {canEdit && adding && (
        <div className="links-add">
          <Picker
            value={kind}
            ariaLabel={t('links.chooseType')}
            className="pill"
            options={LINK_KINDS.map((k) => ({ value: k, label: kindLabel(k) }))}
            onChange={(v) => setKind(v as LinkKind)}
          >
            <span className="label">{kindLabel(kind)}</span><span className="caret"><IconChevronDown /></span>
          </Picker>
          {noCandidates ? (
            <span className="muted small">{t('links.noIssues')}</span>
          ) : (
            <Picker
              value=""
              ariaLabel={t('links.chooseIssue')}
              className="pill"
              searchable
              width={360}
              searchPlaceholder={t('links.searchIssue')}
              options={candidates}
              onChange={create}
            >
              <span className="label">{t('links.chooseIssue')}</span><span className="caret"><IconChevronDown /></span>
            </Picker>
          )}
          <button className="btn btn-sm btn-ghost" onClick={() => setAdding(false)}>{t('app.cancel')}</button>
        </div>
      )}
      </div>
    </>
  )
}

/** A group of links (one type): a card dropped on it gets a link of that type. */
function LinkGroup({ kind, enabled, takes, onDrop, lit, children }: { kind: LinkKind; enabled: boolean; takes: (d: Issue) => boolean; onDrop: (d: Issue) => void; lit: boolean; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  const drop = useDropZone(ref, enabled, takes, onDrop)
  return <div ref={ref} data-link-kind={kind} className={`links-group drop-sub ${drop === 'over' || lit ? 'drop-over' : ''}`}>{children}</div>
}
