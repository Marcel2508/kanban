import { PageTabs, useTabParam, type TabDef } from '../../components/Settings'
import { Empty } from '../../components/ui'
import { EmailSettingsView, GeneralSettingsView, SecuritySettingsView, SsoSettingsView } from '../../features/settings/AdminSettings'
import AppearanceSettings from '../../features/theme/AppearanceSettings'
import { useMeData } from '../../hooks'
import { useT } from '../../i18n'
import CustomersAdmin from '../../features/support/CustomersAdmin'
import { ProjectsTab } from './ProjectsTab'
import { UsersTab } from './UsersTab'
import '../../features/oidc/oidc.css'

/**
 * Admin area. Tabs are registered here; each tab renders its own sections built from
 * components/Settings.tsx (SettingsSection, SettingsRow, SaveBar, SecretInput, …).
 * The active tab lives in ?tab=… so it can be linked.
 */
type AdminTab = 'users' | 'customers' | 'projects' | 'general' | 'email' | 'sso' | 'security' | 'appearance'

const TAB_VIEWS: Record<AdminTab, () => React.JSX.Element> = {
  users: UsersTab,
  customers: CustomersAdmin,
  projects: ProjectsTab,
  general: GeneralSettingsView,
  email: EmailSettingsView,
  sso: SsoSettingsView,
  security: SecuritySettingsView,
  appearance: AppearanceSettings,
}

export default function AdminPage() {
  const t = useT()
  const me = useMeData()
  const tabs: TabDef<AdminTab>[] = [
    { id: 'users', label: t('admin.users') },
    { id: 'customers', label: t('support.admin') },
    { id: 'projects', label: t('admin.projects') },
    { id: 'general', label: t('cfg.tab.general') },
    { id: 'email', label: t('cfg.tab.email') },
    { id: 'sso', label: t('cfg.tab.sso') },
    { id: 'security', label: t('cfg.tab.security') },
    { id: 'appearance', label: t('admin.appearance') },
  ]
  const [tab, setTab] = useTabParam(tabs)
  if (!me.user.is_admin) return <div className="page"><Empty>{t('err.forbidden')}</Empty></div>
  const View = TAB_VIEWS[tab]
  return (
    <div className="page page-narrow">
      <header className="page-head"><div className="page-head-main"><h1>{t('nav.admin')}</h1></div></header>
      <PageTabs tabs={tabs} current={tab} onChange={setTab} />
      <View />
    </div>
  )
}
