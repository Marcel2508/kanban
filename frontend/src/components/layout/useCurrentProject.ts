import { useEffect } from 'react'
import { useMatch } from 'react-router'
import type { Me, Project } from '../../api'

const LAST_PROJECT = 'lastProject'

/** Forget the remembered project (e.g. after deleting it). */
export const forgetLastProject = () => localStorage.removeItem(LAST_PROJECT)

/**
 * The project the sidebar shows: the one in the URL, else the last visited one,
 * else the user's default, else the first. Also returns the current section (board/backlog/settings).
 */
export function useCurrentProject(me: Me): { current: Project | undefined; section: string } {
  const match = useMatch('/p/:key/*')
  const routeKey = match?.params.key?.toUpperCase()
  useEffect(() => {
    if (routeKey) localStorage.setItem(LAST_PROJECT, routeKey)
  }, [routeKey])
  const fallbackKey = localStorage.getItem(LAST_PROJECT)
  const def = me.projects.find((p) => p.id === me.user.default_project_id) ?? me.projects[0]
  const current =
    me.projects.find((p) => p.key === routeKey) ??
    me.projects.find((p) => p.key === fallbackKey) ??
    def
  const section = match?.params['*']?.split('/')[0] || 'board'
  return { current, section }
}
