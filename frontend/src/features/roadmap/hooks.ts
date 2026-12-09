// Roadmap mutations (optimistic where dragging) and small UI hooks.

import { useCallback, useState, useSyncExternalStore } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { createVersion, qk, updateIssue, updateVersion, type Issue, type ProjectData, type Version } from '../../api'
import { useInvalidate, useRun } from '../../hooks'
import { useT } from '../../i18n'
import { isMobileLayout, MOBILE_MEDIA } from '../../lib/viewport'
import { ZOOMS, type Zoom } from './scale'

export type EpicDatePatch = { start_date?: string | null; target_date?: string | null }

/**
 * Changes made on the roadmap. Dragged dates show right away (the cached list is updated before
 * the request) and are replaced by the server's data afterwards; a failure shows a toast and the
 * refetch puts the epic back.
 */
export function useRoadmapActions(projectKey: string) {
  const qc = useQueryClient()
  const run = useRun()
  const t = useT()
  const invalidate = useInvalidate()

  const patchEpic = useCallback(async (key: string, body: EpicDatePatch) => {
    // Set before awaiting (the drag preview is gone already, so the bar must not jump back for a
    // frame); cancel a running refetch without reverting the optimistic data.
    // a start date of its own ends "from the previous release" (the server does the same)
    const own = body.start_date ? { start_after_release: false } : {}
    qc.setQueryData<Issue[]>(qk.issues(projectKey), (list) => list?.map((i) => (i.key === key ? { ...i, ...body, ...own } : i)))
    await qc.cancelQueries({ queryKey: qk.issues(projectKey), exact: true }, { revert: false })
    const res = await run(() => updateIssue(key, body))
    invalidate.issueChanged(projectKey, key)
    return res.ok
  }, [qc, run, invalidate, projectKey])

  const moveRelease = useCallback(async (id: number, releaseDate: string) => {
    qc.setQueryData<ProjectData>(qk.project(projectKey), (d) => d && { ...d, versions: d.versions.map((v) => (v.id === id ? { ...v, release_date: releaseDate } : v)) })
    await qc.cancelQueries({ queryKey: qk.project(projectKey), exact: true }, { revert: false })
    const res = await run(() => updateVersion(id, { release_date: releaseDate }))
    invalidate.project(projectKey)
    return res.ok
  }, [qc, run, invalidate, projectKey])

  /** Creates a release; onCreated gets the new version (e.g. to show its flag in a filtered view). */
  const addRelease = useCallback(async (name: string, releaseDate: string, onCreated?: (v: Version) => void) => {
    const res = await run(() => createVersion(projectKey, name, releaseDate), t('roadmap.releaseCreated', { name }))
    if (res.ok) {
      onCreated?.(res.value)
      invalidate.project(projectKey)
    }
    return res.ok
  }, [run, invalidate, projectKey, t])

  return { patchEpic, moveRelease, addRelease }
}

const subscribeMobile = (cb: () => void) => {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return () => {}
  const mq = window.matchMedia(MOBILE_MEDIA)
  mq.addEventListener?.('change', cb)
  return () => mq.removeEventListener?.('change', cb)
}

/** Whether the mobile layout is active (updates when the window is resized or the phone turned). */
export function useMobileLayout(): boolean {
  return useSyncExternalStore(subscribeMobile, isMobileLayout, () => false)
}

const ZOOM_KEY = 'roadmap.zoom'

/** Zoom level, remembered on this device. */
export function useZoom(): [Zoom, (z: Zoom) => void] {
  const [zoom, setZoom] = useState<Zoom>(() => {
    let v: string | null = null
    try { v = localStorage.getItem(ZOOM_KEY) } catch { /* storage blocked */ }
    return v && ZOOMS.includes(v as Zoom) ? (v as Zoom) : 'months'
  })
  const set = useCallback((z: Zoom) => {
    try { localStorage.setItem(ZOOM_KEY, z) } catch { /* storage full or blocked: not remembered */ }
    setZoom(z)
  }, [])
  return [zoom, set]
}
