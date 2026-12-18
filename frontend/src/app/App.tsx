import { lazy, Suspense, useEffect } from 'react'
import { Navigate, Route, Routes, useLocation, useNavigate, useParams } from 'react-router'
import Layout from '../components/layout/Layout'
import { LoadErrorBoundary } from '../components/LoadError'
import { Empty, ListSkeleton, Spinner, toast, Toaster } from '../components/ui'
import { useApplyTheme, useTheme } from '../features/theme/api'
import { useIssue, useMe, useMeData, useSetupStatus, useWindowEvent } from '../hooks'
import { NEW_BUILD_EVENT } from '../lib/build'
import { issueBoardUrl } from '../lib/issueLink'
import { I18nProvider, useDeviceLang, useT } from '../i18n'
import LoginPage from '../pages/auth/LoginPage'
import SetupPage from '../pages/auth/SetupPage'
import BacklogRoute from '../pages/backlog/BacklogPage'
import BoardRoute from '../pages/board/BoardPage'

// Rarely visited pages are split into their own chunks.
const ProjectSettingsRoute = lazy(() => import('../pages/project-settings/ProjectSettingsPage'))
const AdminPage = lazy(() => import('../pages/admin/AdminPage'))
const ProfilePage = lazy(() => import('../pages/profile/ProfilePage'))
const RoadmapRoute = lazy(() => import('../features/roadmap/RoadmapPage'))
const PortalApp = lazy(() => import('../features/portal/PortalApp'))
const SetPasswordPage = lazy(() => import('../features/account/AccountPages').then((m) => ({ default: m.SetPasswordPage })))
const ChangePasswordPage = lazy(() => import('../features/account/AccountPages').then((m) => ({ default: m.ChangePasswordPage })))

/** Auth gate (setup → login → app), document language/title, theme and routes. */
export default function App() {
  const me = useMe()
  const setup = useSetupStatus(me.data === null)
  const location = useLocation()

  const theme = useTheme()
  useApplyTheme(theme.data)
  const appName = theme.data?.app_name ?? me.data?.app_name ?? setup.data?.app_name ?? 'Kanban'

  const deviceLang = useDeviceLang()
  const lang = me.data?.user.lang ?? deviceLang
  useEffect(() => {
    document.documentElement.lang = lang
    // Signed in, the notification hook owns the title (adds the unread count).
    if (!me.data) document.title = appName
  }, [lang, appName, me.data])

  let content
  if (location.pathname === '/set-password') {
    // invitation / reset link: works signed out (and signed in, e.g. another account in this browser)
    content = <Suspense fallback={<div className="center-screen"><Spinner /></div>}><SetPasswordPage appName={appName} /></Suspense>
  } else if (me.isLoading || (me.data === null && setup.isLoading)) {
    content = <div className="center-screen"><Spinner /></div>
  } else if (me.isError) {
    content = <div className="center-screen"><Empty>Server nicht erreichbar / server unreachable</Empty></div>
  } else if (me.data === null) {
    content = setup.data?.needed ? <SetupPage appName={appName} tokenRequired={!!setup.data.token_required} /> : <LoginPage appName={appName} />
  } else if (me.data?.user.must_change_password) {
    // an admin set the password: nothing else answers until the user chose their own
    content = <Suspense fallback={<div className="center-screen"><Spinner /></div>}><ChangePasswordPage appName={appName} username={me.data.user.username} /></Suspense>
  } else if (me.data?.user.customer_id) {
    // customer accounts only have the portal
    content = <Suspense fallback={<div className="center-screen"><Spinner /></div>}><PortalApp /></Suspense>
  } else {
    content = (
      <Routes>
        <Route element={<Layout />}>
          <Route index element={<Home />} />
          <Route path="p/:key/board" element={<BoardRoute />} />
          <Route path="p/:key/backlog" element={<BacklogRoute />} />
          <Route path="p/:key/roadmap" element={<Lazy><RoadmapRoute /></Lazy>} />
          <Route path="p/:key/settings" element={<Lazy><ProjectSettingsRoute /></Lazy>} />
          <Route path="i/:issueKey" element={<IssueRedirect />} />
          <Route path="admin" element={<Lazy><AdminPage /></Lazy>} />
          <Route path="profile" element={<Lazy><ProfilePage /></Lazy>} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Route>
      </Routes>
    )
  }

  return (
    <I18nProvider lang={lang}>
      {/* navigating elsewhere tries again */}
      <LoadErrorBoundary resetKey={location.pathname}>{content}</LoadErrorBoundary>
      <Toaster />
      <NewBuildNotice />
    </I18nProvider>
  )
}

/** A tab opened before a deploy: offers to load the new build (see lib/build.ts). */
function NewBuildNotice() {
  const t = useT()
  useWindowEvent(NEW_BUILD_EVENT, () =>
    toast(t('app.newVersion'), 'ok', { label: t('app.reload'), run: () => window.location.reload() }, { closeLabel: t('app.close') }),
  )
  return null
}

const Lazy = ({ children }: { children: React.ReactNode }) => <Suspense fallback={<ListSkeleton />}>{children}</Suspense>

/** Redirects to the user's default project (or the first visible one). */
function Home() {
  const t = useT()
  const me = useMeData()
  const def = me.projects.find((p) => p.id === me.user.default_project_id) ?? me.projects[0]
  if (def) return <Navigate to={`/p/${def.key}/board`} replace />
  return (
    <div className="page">
      <Empty>{me.user.is_admin ? t('nav.noProjectsAdmin') : t('nav.noProjects')}</Empty>
    </div>
  )
}

/** /i/WEB-12 → open the issue on its project's board (?full=1, a new tab: full screen). */
function IssueRedirect() {
  const { issueKey } = useParams()
  const navigate = useNavigate()
  const { search } = useLocation()
  const t = useT()
  const issue = useIssue(issueKey)
  useEffect(() => {
    if (issue.data) navigate(issueBoardUrl(issue.data.project_key, issue.data.key, search), { replace: true })
  }, [issue.data, navigate, search])
  if (issue.isError) return <div className="page"><Empty>{t('app.notFound')}</Empty></div>
  return <div className="center-screen"><Spinner /></div>
}
