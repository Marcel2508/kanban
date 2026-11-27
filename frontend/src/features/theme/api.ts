import { useEffect } from 'react'
import { useQuery } from '@tanstack/react-query'
import { api, get, put } from '../../api'
import { accentCSS, DEFAULT_ACCENT, markSVG } from './color'

export interface Theme {
  app_name: string
  default_app_name: string
  accent: string // '' = built-in palette
  logo_url: string | null
  version: string
}

export const THEME_KEY = ['theme'] as const

/** Public theme (also used before login). */
export function useTheme() {
  return useQuery({
    queryKey: THEME_KEY,
    queryFn: () => get<Theme>('/theme'),
    staleTime: 60_000,
    refetchOnWindowFocus: true,
  })
}

export const saveTheme = (body: { app_name?: string; accent?: string }) => put<Theme>('/admin/theme', body)
export const deleteLogo = () => api<Theme>('/admin/theme/logo', { method: 'DELETE' })
export function uploadLogo(file: File) {
  const form = new FormData()
  form.append('file', file, file.name)
  return api<Theme>('/admin/theme/logo', { method: 'POST', form })
}

const STYLE_ID = 'kanban-theme'

/** Inject (or remove) the accent override CSS. Used live by the appearance preview too. */
export function applyAccent(accent: string) {
  let el = document.getElementById(STYLE_ID) as HTMLStyleElement | null
  const css = accentCSS(accent)
  if (!css) {
    el?.remove()
    return
  }
  if (!el) {
    el = document.createElement('style')
    el.id = STYLE_ID
    document.head.appendChild(el)
  }
  el.textContent = css
}

function applyFavicon(theme: Theme) {
  let link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
  if (!link) {
    link = document.createElement('link')
    link.rel = 'icon'
    document.head.appendChild(link)
  }
  if (theme.logo_url) {
    link.removeAttribute('type')
    link.href = theme.logo_url
  } else {
    link.type = 'image/svg+xml'
    link.href = 'data:image/svg+xml,' + encodeURIComponent(markSVG(theme.accent || DEFAULT_ACCENT))
  }
}

/** Apply the server theme to the document (accent CSS, favicon). Mount once at the app root. */
export function useApplyTheme(theme: Theme | undefined) {
  useEffect(() => {
    if (!theme) return
    applyAccent(theme.accent)
    applyFavicon(theme)
  }, [theme])
}
