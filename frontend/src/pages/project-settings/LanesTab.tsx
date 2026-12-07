import { useEffect, useState } from 'react'
import { DragDropContext, Draggable, Droppable, type DropResult } from '@hello-pangea/dnd'
import { ApiError, createLane, deleteLane, reorderLanes, updateLane, updateProject, type Lane, type ProjectData } from '../../api'
import { confirmDialog } from '../../components/Dialog'
import { Select } from '../../components/Picker'
import { ErrorNote, Field, IconGrip, IconTrash, Modal, StatusDot } from '../../components/ui'
import { useInvalidate, useIssuesWithClosed, useRun, useSubmit } from '../../hooks'
import { errorText, useT } from '../../i18n'
import { toast } from '../../components/ui/toast'
import { laneTone } from '../../lib/lanes'
import { NameInput } from './fields'
import '../../features/support/support.css'

/** Lane list with drag-to-reorder, inline rename, done flag, WIP limit and delete. */
export function LanesTab({ data, canManage }: { data: ProjectData; canManage: boolean }) {
  const t = useT()
  const run = useRun()
  const invalidate = useInvalidate()
  const issues = useIssuesWithClosed(data.project.key)
  const [lanes, setLanes] = useState(data.lanes)
  useEffect(() => setLanes(data.lanes), [data.lanes])
  const [newLane, setNewLane] = useState('')
  const [deleting, setDeleting] = useState<Lane | null>(null)
  const refresh = () => invalidate.project(data.project.key)

  const saveLane = async (l: Lane, body: Partial<Pick<Lane, 'name' | 'is_done' | 'wip_limit'>>) => {
    if ((await run(() => updateLane(l.id, body))).ok) refresh()
  }
  // support boards: which lane means "waiting for the customer" (one or none)
  const support = !!data.project.is_support
  const waiting = data.project.waiting_lane_id ?? null
  const setWaiting = async (id: number | null) => {
    if ((await run(() => updateProject(data.project.key, { waiting_lane_id: id }))).ok) refresh()
  }

  const onDragEnd = async (r: DropResult) => {
    if (!r.destination || r.destination.index === r.source.index) return
    const next = [...lanes]
    const [moved] = next.splice(r.source.index, 1)
    if (!moved) return
    next.splice(r.destination.index, 0, moved)
    setLanes(next) // optimistic
    const res = await run(() => reorderLanes(data.project.key, next.map((l) => l.id)))
    if (res.ok) refresh()
    else setLanes(data.lanes)
  }

  const add = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!newLane.trim()) return
    if (!(await run(() => createLane(data.project.key, newLane))).ok) return
    setNewLane('')
    refresh()
  }

  const askDelete = async (l: Lane) => {
    // Lanes with issues need a target lane (separate dialog). The list includes closed sprints; the
    // server's "lane_not_empty" opens the dialog too (list still loading, or an issue added meanwhile).
    if ((issues.data ?? []).some((i) => i.lane_id === l.id)) { setDeleting(l); return }
    const ok = await confirmDialog({ title: t('settings.deleteLaneTitle', { name: l.name }), confirmLabel: t('app.delete'), danger: true })
    if (!ok) return
    try {
      await deleteLane(l.id)
      refresh()
    } catch (e) {
      if (e instanceof ApiError && e.code === 'lane_not_empty') setDeleting(l)
      else toast(errorText(t, e), 'err')
    }
  }

  return (
    <section className="card-section">
      <h2>{t('settings.lanes')}</h2>
      <DragDropContext onDragEnd={onDragEnd}>
        <Droppable droppableId="lanes" isDropDisabled={!canManage}>
          {(dp) => (
            <div ref={dp.innerRef} {...dp.droppableProps} className={`lane-list ${support ? 'has-waiting' : ''}`}>
              <div className="lane-row lane-row-head muted small">
                <span />
                <span />
                <span>{t('settings.laneName')}</span>
                <span title={t('settings.laneDoneHint')}>{t('settings.laneDone')}</span>
                {support && <span>{t('support.waitingLane')}</span>}
                <span title={t('settings.wipHint')}>{t('settings.wip')}</span>
                <span />
              </div>
              {lanes.map((l, idx) => (
                <Draggable key={l.id} draggableId={String(l.id)} index={idx} isDragDisabled={!canManage}>
                  {(p) => (
                    <div ref={p.innerRef} {...p.draggableProps} className="lane-row">
                      <span {...p.dragHandleProps} className="grip" title={t('settings.dragToReorder')}><IconGrip /></span>
                      <StatusDot tone={laneTone(l, lanes)} />
                      <LaneName lane={l} disabled={!canManage} onSave={(name) => saveLane(l, { name })} />
                      <label className="lane-done" title={t('settings.laneDoneHint')}>
                        <input type="checkbox" disabled={!canManage || (support && waiting === l.id)} checked={l.is_done} onChange={(e) => saveLane(l, { is_done: e.target.checked })} />
                        <span className="lane-inline-label">{t('settings.laneDone')}</span>
                      </label>
                      {support && (
                        <label className="lane-waiting">
                          <input type="radio" name="waiting-lane" disabled={!canManage || l.is_done} checked={waiting === l.id} onChange={() => setWaiting(l.id)}
                            aria-label={t('support.waitingFor', { lane: l.name })} />
                          <span className="lane-inline-label">{t('support.waitingLane')}</span>
                        </label>
                      )}
                      <label className="lane-wip" title={t('settings.wipHint')}>
                        <span className="lane-inline-label">{t('settings.wip')}</span>
                        <WipInput lane={l} disabled={!canManage} onSave={(v) => saveLane(l, { wip_limit: v })} />
                      </label>
                      {canManage ? <button className="icon-btn danger lane-del" title={t('settings.deleteLane')} aria-label={t('settings.deleteLane')} onClick={() => askDelete(l)}><IconTrash /></button> : <span className="lane-del" />}
                    </div>
                  )}
                </Draggable>
              ))}
              {dp.placeholder}
            </div>
          )}
        </Droppable>
      </DragDropContext>
      {support && (
        <p className="muted small lane-waiting-note">
          {t('support.waitingNote')}
          {waiting && canManage && <> <button type="button" className="link-btn" onClick={() => setWaiting(null)}>{t('support.waitingClear')}</button></>}
        </p>
      )}
      {canManage && (
        <form className="inline-form" onSubmit={add}>
          <input className="input input-sm" placeholder={t('settings.laneName')} value={newLane} onChange={(e) => setNewLane(e.target.value)} />
          <button className="btn btn-sm">{t('settings.addLane')}</button>
        </form>
      )}
      {deleting && <DeleteLaneModal lane={deleting} lanes={lanes} projectKey={data.project.key} onClose={() => setDeleting(null)} />}
    </section>
  )
}

/** Controlled WIP input that follows server updates (e.g. from other users). */
function WipInput({ lane, disabled, onSave }: { lane: Lane; disabled: boolean; onSave: (v: number) => void }) {
  const [v, setV] = useState(String(lane.wip_limit))
  useEffect(() => setV(String(lane.wip_limit)), [lane.wip_limit])
  const commit = () => {
    const n = Math.max(0, Math.floor(Number(v) || 0))
    setV(String(n))
    if (n !== lane.wip_limit) onSave(n)
  }
  return (
    <input className="input input-sm wip" type="number" min={0} disabled={disabled} value={v}
      onChange={(e) => setV(e.target.value)} onBlur={commit} onKeyDown={(e) => e.key === 'Enter' && e.currentTarget.blur()} />
  )
}

/** Inline lane rename; empty names revert. */
function LaneName({ lane, disabled, onSave }: { lane: Lane; disabled: boolean; onSave: (n: string) => void }) {
  return <NameInput className="lane-name" value={lane.name} ariaLabel={lane.name} disabled={disabled} onSave={onSave} />
}

/** Deleting a non-empty lane: choose where its issues go. */
function DeleteLaneModal({ lane, lanes, projectKey, onClose }: { lane: Lane; lanes: Lane[]; projectKey: string; onClose: () => void }) {
  const t = useT()
  const invalidate = useInvalidate()
  const { error, submit } = useSubmit()
  const others = lanes.filter((l) => l.id !== lane.id)
  const [target, setTarget] = useState(others[0]?.id)
  const confirm = async () => {
    if (!(await submit(() => deleteLane(lane.id, target)))) return
    invalidate.allIssueLists()
    invalidate.project(projectKey)
    onClose()
  }
  return (
    <Modal title={`${t('settings.deleteLane')}: ${lane.name}`} onClose={onClose}>
      <div className="stack">
        <Field label={t('settings.moveIssuesTo')}>
          <Select
            ariaLabel={t('settings.moveIssuesTo')}
            value={String(target)}
            onChange={(v) => setTarget(Number(v))}
            options={others.map((l) => ({ value: String(l.id), label: l.name, icon: <StatusDot tone={laneTone(l, lanes)} /> }))}
          />
        </Field>
        <ErrorNote error={error} />
        <div className="row-end">
          <button className="btn" onClick={onClose}>{t('app.cancel')}</button>
          <button className="btn btn-danger" onClick={confirm}>{t('app.delete')}</button>
        </div>
      </div>
    </Modal>
  )
}
