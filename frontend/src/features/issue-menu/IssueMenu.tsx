// Right-click menu of an issue (board cards, backlog rows, the issue lists in the panel): open, copy,
// move to the top or bottom of its list, change status, sprint, assignee, priority and epic, watch,
// duplicate, delete. Desktop only: on touch screens a long press drags, and the panel has everything.
// Shift + right-click keeps the browser's own menu.

import { useEffect, useMemo, useState, type MouseEvent as ReactMouseEvent } from 'react'
import { cloneIssue, deleteIssue, updateIssue, watchIssue, type Issue, type IssuePatch, type ProjectData } from '../../api'
import { ContextMenu, type MenuEntry, type MenuItem } from '../../components/ContextMenu'
import { confirmDialog } from '../../components/Dialog'
import { assigneeOptions, priorityOptions, sprintOptions, statusOptions } from '../../components/issue/options'
import { TypeIcon } from '../../components/issue/Types'
import type { PickerOption } from '../../components/Picker'
import { confirmJoinActiveSprint, joinsActiveSprint } from '../../components/sprint/joinActiveSprint'
import { IconArrowUp, IconCopy, IconExternal, IconEye, IconLink, IconTrash, toast } from '../../components/ui'
import { APP_EVENTS, useInvalidate, useIssue, useIssues, useMeData, useMoveIssue, useOpenIssue, useProject, useRun } from '../../hooks'
import { errorText, useT, type T } from '../../i18n'
import { copyText } from '../../lib/clipboard'
import { epicIndex } from '../../lib/epics'
import { projectOfKey } from '../../lib/issueKeys'
import { newTabUrl, openIssueInNewTab } from '../../lib/issueLink'
import { isCoarsePointer } from '../../lib/viewport'
import './issue-menu.css'

/** Where the issue was right-clicked. */
export interface IssueMenuContext {
  /** opens the issue the way a click there does */
  open: () => void
  /** the list the issue is in, in its order (offers "move to top/bottom"); leave out where order means nothing */
  siblings?: Issue[]
  /** the issue can't be moved here (e.g. it is in a closed sprint) */
  fixed?: boolean
}

interface Request {
  id: number
  x: number
  y: number
  issue: Issue
  ctx: IssueMenuContext
}

let show: ((r: Omit<Request, 'id'>) => void) | null = null

/**
 * onContextMenu for an issue row or card. Does nothing (the browser's menu shows) with Shift + right-click,
 * on touch screens, during a drag and without a mounted <IssueMenuHost/>.
 */
export function issueMenuProps(issue: Issue, ctx: IssueMenuContext) {
  return {
    onContextMenu: (e: ReactMouseEvent<HTMLElement>) => {
      // from the keyboard (context menu key, Shift+F10): no pointer, and Shift is part of the shortcut
      const keyboard = (e.nativeEvent as PointerEvent).pointerType === '' || (e.clientX === 0 && e.clientY === 0)
      if ((e.shiftKey && !keyboard) || !show || isCoarsePointer() || document.querySelector('.dragging')) return
      e.preventDefault()
      e.stopPropagation()
      let { clientX: x, clientY: y } = e
      // opened from the keyboard: below the focused element
      if (keyboard) {
        const r = e.currentTarget.getBoundingClientRect()
        x = r.left + 12
        y = r.bottom
      }
      show({ x, y, issue, ctx })
    },
  }
}

/** Renders the issue menu; mount once (Layout). */
export function IssueMenuHost() {
  const [req, setReq] = useState<Request | null>(null)
  useEffect(() => {
    let n = 0
    const mine = (r: Omit<Request, 'id'>) => setReq({ ...r, id: ++n })
    show = mine
    return () => { if (show === mine) show = null }
  }, [])
  if (!req) return null
  return <IssueMenu key={req.id} req={req} onClose={() => setReq(null)} />
}

function IssueMenu({ req, onClose }: { req: Request; onClose: () => void }) {
  const t = useT()
  const { ctx } = req
  const projectKey = projectOfKey(req.issue.key)
  const project = useProject(projectKey)
  const all = useIssues(projectKey)
  // the issue as it is now (live updates may change it while the menu is open)
  const issue = all.data?.find((i) => i.id === req.issue.id) ?? req.issue
  const detail = useIssue(issue.key) // watchers
  const me = useMeData()
  const actions = useMenuActions(issue, ctx)
  const data = project.data
  const types = data?.issue_types ?? []
  const epics = useMemo(() => epicIndex(all.data ?? [], types), [all.data, types])

  const entries = data ? menuEntries({ t, issue, ctx, data, epics: epics.epics, meId: me.user.id, watching: detail.data?.watcher_ids.includes(me.user.id), actions }) : []
  return (
    <ContextMenu
      x={req.x}
      y={req.y}
      label={issue.key}
      header={<><span className="issue-key">{issue.key}</span><span className="ctx-title">{issue.title}</span></>}
      entries={entries}
      onClose={onClose}
    />
  )
}

type Actions = ReturnType<typeof useMenuActions>

/** The menu's entries; what the user may not do (viewers, epics, subtasks, closed sprints) is left out. */
export function menuEntries({ t, issue, ctx, data, epics, meId, watching, actions }: {
  t: T
  issue: Issue
  ctx: IssueMenuContext
  data: ProjectData
  epics: Issue[]
  meId: number
  /** undefined while the issue's watchers load */
  watching: boolean | undefined
  actions: Actions
}): MenuEntry[] {
  const canEdit = data.project.role !== 'viewer'
  // issues of a closed sprint are its history: no moving, no other sprint (subtasks share their parent's sprint)
  const fixed = !!ctx.fixed || data.sprints.some((s) => s.id === issue.sprint_id && s.state === 'closed')
  const epicType = data.issue_types.find((x) => x.is_epic)
  const isEpic = !!epicType && issue.type_id === epicType.id
  const sub = issue.parent_id !== null
  const item = (id: string, label: string, run: () => void, more: Partial<MenuItem> = {}): MenuItem => ({ kind: 'item', id, label, run, ...more })
  const choices = (opts: PickerOption[], current: string, pick: (v: string) => void): MenuItem[] =>
    opts.map((o) => item(o.value || 'none', o.label, () => { if (o.value !== current) pick(o.value) }, { icon: o.icon ?? null, hint: o.hint, keywords: o.keywords, checked: o.value === current }))
  const labelOf = (opts: PickerOption[], current: string) => opts.find((o) => o.value === current)?.label

  const out: MenuEntry[] = [
    item('open', t('menu.open'), ctx.open, { icon: null }),
    item('newTab', t('issue.openNewTab'), () => openIssueInNewTab(issue.key), { icon: <IconExternal /> }),
    item('copyLink', t('app.copyLink'), actions.copyLink, { icon: <IconLink /> }),
    item('copyKey', t('menu.copyKey'), actions.copyKey, { icon: null }),
  ]
  if (!canEdit) {
    out.push({ kind: 'sep', id: 's-watch' })
    out.push(watchItem())
    return out
  }

  const rest = (ctx.siblings ?? []).filter((i) => i.id !== issue.id)
  if (!fixed && rest.length > 0) {
    const pos = ctx.siblings!.findIndex((i) => i.id === issue.id)
    out.push({ kind: 'sep', id: 's-move' })
    out.push(item('top', t('menu.moveTop'), () => actions.move(null, rest[0]!), { icon: <IconArrowUp />, disabled: pos === 0 }))
    out.push(item('bottom', t('menu.moveBottom'), () => actions.move(rest[rest.length - 1]!, null), { icon: <span className="ctx-down"><IconArrowUp /></span>, disabled: pos === ctx.siblings!.length - 1 }))
  }

  out.push({ kind: 'sep', id: 's-fields' })
  const lanes = statusOptions(data.lanes)
  out.push({ kind: 'sub', id: 'status', label: t('issue.status'), icon: null, hint: labelOf(lanes, String(issue.lane_id)), items: choices(lanes, String(issue.lane_id), (v) => actions.update({ lane_id: Number(v) })) })
  if (data.project.use_sprints && !isEpic && !sub && !fixed) {
    const sprints = sprintOptions(data.sprints, t)
    const cur = issue.sprint_id ? String(issue.sprint_id) : ''
    out.push({
      kind: 'sub', id: 'sprint', label: t('issue.sprint'), icon: null, hint: cur ? labelOf(sprints, cur) : undefined,
      items: choices(sprints, cur, (v) => actions.sprint(v ? Number(v) : null, data)),
    })
  }
  const people = assigneeOptions(data.members, t, issue.assignee_id, meId)
  const assignee = issue.assignee_id ? String(issue.assignee_id) : ''
  if (issue.assignee_id !== meId && data.members.some((m) => m.user_id === meId && m.is_active)) {
    out.push(item('assignMe', t('issue.assignMe'), () => actions.update({ assignee_id: meId }), { icon: null }))
  }
  out.push({
    kind: 'sub', id: 'assignee', label: t('issue.assignee'), icon: null, hint: assignee ? labelOf(people, assignee) : undefined, searchable: true, searchPlaceholder: t('app.search'), empty: t('app.noResults'),
    items: choices(people, assignee, (v) => actions.update({ assignee_id: v ? Number(v) : null })),
  })
  const prios = priorityOptions(t)
  out.push({ kind: 'sub', id: 'priority', label: t('issue.priority'), icon: null, hint: labelOf(prios, issue.priority), items: choices(prios, issue.priority, (v) => actions.update({ priority: v as Issue['priority'] })) })
  if (epicType && !isEpic && !sub) {
    const epicOpts: PickerOption[] = [
      { value: '', label: t('issue.noEpic') },
      ...epics.map((e) => ({ value: String(e.id), label: e.title, hint: e.key, icon: <TypeIcon type={epicType} /> })),
    ]
    out.push({
      kind: 'sub', id: 'epic', label: t('issue.epic'), icon: null, hint: issue.epic_id ? labelOf(epicOpts, String(issue.epic_id)) ?? issue.epic_key ?? undefined : undefined, searchable: epics.length > 8, searchPlaceholder: t('issue.epicSearch'), empty: t('menu.noEpics'),
      items: choices(epicOpts, issue.epic_id ? String(issue.epic_id) : '', (v) => actions.update({ epic_id: v ? Number(v) : null })),
    })
  }

  out.push({ kind: 'sep', id: 's-more' })
  out.push(watchItem())
  out.push(item('duplicate', t('issue.duplicate'), () => actions.duplicate(false), { icon: <IconCopy /> }))
  if (issue.subtask_count > 0) out.push(item('duplicateAll', t('issue.duplicateWithSubtasks'), () => actions.duplicate(true), { icon: <IconCopy /> }))
  out.push({ kind: 'sep', id: 's-delete' })
  out.push(item('delete', t('app.delete'), actions.remove, { icon: <IconTrash />, danger: true }))
  return out

  function watchItem(): MenuItem {
    return item('watch', watching ? t('issue.unwatch') : t('issue.watch'), () => actions.toggleWatch(!!watching), { icon: <IconEye />, disabled: watching === undefined })
  }
}

/** What the menu's entries do; each refreshes the lists and details the issue appears in. */
function useMenuActions(issue: Issue, ctx: IssueMenuContext) {
  const projectKey = projectOfKey(issue.key)
  const t = useT()
  const run = useRun()
  const invalidate = useInvalidate()
  const move = useMoveIssue(projectKey)
  const openIssue = useOpenIssue()

  // the issue, the lists, its parent's subtasks and its epic's issues and progress
  const changed = () => {
    invalidate.issueChanged(projectKey, issue.key, issue.parent_key)
    if (issue.epic_key) invalidate.issue(issue.epic_key)
  }

  const copy = async (text: string) => {
    if (await copyText(text)) toast(t('app.copied'))
    else toast(`${t('app.copyFailed')}: ${text}`, 'err')
  }

  const update = async (body: IssuePatch) => {
    const res = await run(() => updateIssue(issue.key, body))
    if (!res.ok) return
    changed()
    // the epics' issue lists and progress change too
    if ('epic_id' in body) for (const k of new Set([issue.epic_key, res.value.epic_key])) if (k) invalidate.issue(k)
  }

  return {
    copyLink: () => copy(window.location.origin + newTabUrl(issue.key)),
    copyKey: () => copy(issue.key),
    update,
    sprint: async (to: number | null, data: ProjectData) => {
      const joining = joinsActiveSprint(data.sprints, issue.sprint_id, to)
      if (joining && !(await confirmJoinActiveSprint(t, joining))) return
      await update({ sprint_id: to })
    },
    /** between new neighbours in its list (null: the list's edge), like drag & drop */
    move: async (prev: Issue | null, next: Issue | null) => {
      try {
        await move.mutateAsync({ issue, prev, next })
      } catch (e) {
        toast(errorText(t, e), 'err')
        return
      }
      // the panel lists (subtasks, an epic's issues) show the order of the parent's detail
      for (const k of [issue.parent_key, issue.epic_key]) if (k) invalidate.issue(k)
    },
    toggleWatch: async (watching: boolean) => {
      if (!(await run(() => watchIssue(issue.key, !watching))).ok) return
      toast(watching ? t('issue.unwatched') : t('issue.watching'))
      invalidate.issue(issue.key)
    },
    duplicate: async (withSubtasks: boolean) => {
      const res = await run(() => cloneIssue(issue.key, withSubtasks))
      if (!res.ok) return
      const key = res.value.key
      toast(t('issue.duplicated', { key }), 'ok', { label: t('menu.open'), run: () => openIssue(key) })
      invalidate.issueChanged(projectKey, undefined, issue.parent_key)
      if (issue.epic_key) invalidate.issue(issue.epic_key)
    },
    remove: async () => {
      const ok = await confirmDialog({ title: t('issue.deleteTitle'), message: t('issue.deleteConfirm', { key: issue.key }), confirmLabel: t('app.delete'), danger: true })
      if (!ok || !(await run(() => deleteIssue(issue.key))).ok) return
      invalidate.issueChanged(projectKey, undefined, issue.parent_key)
      if (issue.epic_key) invalidate.issue(issue.epic_key)
      // Layout closes the panel if it shows the issue or one of its subtasks (deleted with it)
      window.dispatchEvent(new CustomEvent(APP_EVENTS.issueDeleted, { detail: issue.key }))
    },
    open: ctx.open,
  }
}
