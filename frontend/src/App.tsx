import { useEffect } from 'react'
import { Navigate, Route, Routes, useNavigate, useParams } from 'react-router'
import { useQuery } from '@tanstack/react-query'
import { get } from './api'
import { useIssue, useMe, useMeData } from './hooks'
import { browserLang, I18nProvider, useT } from './i18n'
import { Empty, Spinner, Toaster } from './components/ui'
import Layout from './components/Layout'
import Login from './pages/Login'
import Setup from './pages/Setup'
import Board from './pages/Board'
import Backlog from './pages/Backlog'
import ProjectSettings from './pages/ProjectSettings'
import Admin from './pages/Admin'
import Profile from './pages/Profile'
import { useApplyTheme, useTheme } from './features/theme/api'

export default function App() {
  const me = useMe()
  const setup = useQuery({
    queryKey: ['setup'],
    queryFn: () => get<{ needed: boolean; app_name: string; token_required?: boolean }>('/setup'),
    enabled: me.data === null,
  })

  const theme = useTheme()
  useApplyTheme(theme.data)
  const appName = theme.data?.app_name ?? me.data?.app_name ?? setup.data?.app_name ?? 'Kanban'

  const lang = me.data?.user.lang ?? browserLang()
  useEffect(() => {
    document.documentElement.lang = lang
    // Signed in, the notification hook owns the title (adds the unread count).
    if (!me.data) document.title = appName
  }, [lang, appName, me.data])

  let content
  if (me.isLoading || (me.data === null && setup.isLoading)) {
    content = <div className="center-screen"><Spinner /></div>
  } else if (me.isError) {
    content = <div className="center-screen"><Empty>Server nicht erreichbar / server unreachable</Empty></div>
  } else if (me.data === null) {
    content = setup.data?.needed ? <Setup appName={appName} tokenRequired={!!setup.data.token_required} /> : <Login appName={appName} />
  } else {
    content = (
      <Routes>
        <Route element={<Layout />}>
          <Route index element={<Home />} />
          <Route path="p/:key/board" element={<Board />} />
          <Route path="p/:key/backlog" element={<Backlog />} />
          <Route path="p/:key/settings" element={<ProjectSettings />} />
          <Route path="i/:issueKey" element={<IssueRedirect />} />
          <Route path="admin" element={<Admin />} />
          <Route path="profile" element={<Profile />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Route>
      </Routes>
    )
  }

  return (
    <I18nProvider lang={lang}>
      {content}
      <Toaster />
    </I18nProvider>
  )
}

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

/** /i/WEB-12 → open the issue on its project's board. */
function IssueRedirect() {
  const { issueKey } = useParams()
  const navigate = useNavigate()
  const t = useT()
  const issue = useIssue(issueKey)
  useEffect(() => {
    if (issue.data) navigate(`/p/${issue.data.project_key}/board?issue=${issue.data.key}`, { replace: true })
  }, [issue.data, navigate])
  if (issue.isError) return <div className="page"><Empty>{t('app.notFound')}</Empty></div>
  return <div className="center-screen"><Spinner /></div>
}
