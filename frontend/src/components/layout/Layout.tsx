import { lazy, Suspense, useEffect, useState } from 'react'
import { Outlet, useLocation, useNavigate, useSearchParams } from 'react-router'
import { useQueryClient } from '@tanstack/react-query'
import { logout, qk, type IssueDetail } from '../../api'
import { AttachmentViewerHost } from '../../features/attachments/AttachmentViewer'
import { IssueMenuHost } from '../../features/issue-menu/IssueMenu'
import NotificationBell from '../../features/notifications/NotificationBell'
import { useNotificationStream } from '../../features/notifications/api'
import { Brand } from '../../features/theme/Brand'
import { useTheme } from '../../features/theme/api'
import { APP_EVENTS, useMeData, useWindowEvent } from '../../hooks'
import { useT } from '../../i18n'
import { projectBadge } from '../../lib/format'
import { DialogHost } from '../Dialog'
import { LoadErrorBoundary } from '../LoadError'
import { withoutPanel } from '../../lib/issueLink'
import { useFullPanel } from '../issue-panel/fullPanel'
import { PanelLoading } from '../issue-panel/PanelLoading'
import { IconMenu, IconSearch } from '../ui'
import { SearchModal } from './SearchModal'
import { pageChanged, panelDepth } from './panelHistory'
import { ShortcutsModal } from './ShortcutsModal'
import { Sidebar } from './Sidebar'
import { useCurrentProject } from './useCurrentProject'
import { useGlobalShortcuts } from './useGlobalShortcuts'

// The panel brings the Markdown renderer/editor; load it on first use.
const IssuePanel = lazy(() => import('../issue-panel/IssuePanel'))

/** Signed-in app shell: sidebar (drawer on mobile), page outlet, issue panel (?issue=KEY), global dialogs. */
export default function Layout() {
  const t = useT()
  const me = useMeData()
  const qc = useQueryClient()
  const location = useLocation()
  const navigate = useNavigate()
  const [params, setParams] = useSearchParams()
  const [searchOpen, setSearchOpen] = useState(false)
  const [helpOpen, setHelpOpen] = useState(false)
  const [navOpen, setNavOpen] = useState(false)
  const theme = useTheme()
  const { current, section } = useCurrentProject(me)

  useNotificationStream(theme.data?.app_name ?? me.app_name)
  useGlobalShortcuts({ projectKey: current?.key, onSearch: () => setSearchOpen(true), onHelp: () => setHelpOpen(true) })
  useEffect(() => setNavOpen(false), [location.pathname])

  const openIssue = params.get('issue')
  const fullPanel = useFullPanel()
  const closeIssue = () => {
    // Opened by a push from this page: go back, so the next "back" leaves the page as expected.
    const depth = panelDepth(location.state)
    // going back would also undo what changed on the page meanwhile (e.g. the roadmap's filters)
    if (depth > 0 && !pageChanged(location.state)) {
      navigate(-depth)
      return
    }
    setParams(new URLSearchParams(withoutPanel(location.search)), { replace: true })
  }

  // deleted elsewhere (e.g. the right-click menu): close the panel showing it or one of its subtasks
  useWindowEvent(APP_EVENTS.issueDeleted, (e) => {
    const key = (e as CustomEvent<string>).detail
    if (!openIssue) return
    if (openIssue === key || qc.getQueryData<IssueDetail>(qk.issue(openIssue))?.parent_key === key) closeIssue()
  })

  const signOut = async () => {
    await logout()
    qc.clear()
    window.location.href = '/'
  }

  return (
    <div className={`app ${openIssue ? 'has-panel' : ''} ${openIssue && fullPanel.full ? 'full-panel' : ''}`}>
      <header className="mobile-bar">
        <button className="icon-btn" aria-label={t('nav.menu')} onClick={() => setNavOpen(true)}><IconMenu /></button>
        <div className="brand">
          {current ? <><span className="project-badge project-badge-sm">{projectBadge(current.key)}</span><span>{current.name}</span></> : <Brand size={22} />}
        </div>
        <NotificationBell variant="mobile" />
        <button className="icon-btn" aria-label={t('app.search')} onClick={() => setSearchOpen(true)}><IconSearch /></button>
      </header>
      {navOpen && <div className="drawer-backdrop" onClick={() => setNavOpen(false)} />}

      <Sidebar
        me={me}
        current={current}
        section={section}
        open={navOpen}
        onSearch={() => setSearchOpen(true)}
        onHelp={() => setHelpOpen(true)}
        onLogout={signOut}
      />

      {/* a full screen panel covers the page: keep its controls out of the tab order */}
      <main className="main" inert={!!openIssue && fullPanel.full}>
        {/* a page that fails to load shows a reload button here, the sidebar stays */}
        <LoadErrorBoundary resetKey={location.pathname}><Outlet /></LoadErrorBoundary>
      </main>

      {openIssue && (
        <LoadErrorBoundary key={openIssue} wrap={(m) => <aside className={`panel ${fullPanel.full ? 'full' : ''}`} aria-label={openIssue}>{m}</aside>}>
        <Suspense fallback={<aside className={`panel ${fullPanel.full ? 'full' : ''}`} aria-label={openIssue}><PanelLoading onClose={closeIssue} /></aside>}>
          <IssuePanel key={openIssue} issueKey={openIssue} onClose={closeIssue} full={fullPanel} />
        </Suspense>
        </LoadErrorBoundary>
      )}
      {searchOpen && <SearchModal onClose={() => setSearchOpen(false)} />}
      {helpOpen && <ShortcutsModal onClose={() => setHelpOpen(false)} />}
      <AttachmentViewerHost />
      <IssueMenuHost />
      <DialogHost />
    </div>
  )
}
