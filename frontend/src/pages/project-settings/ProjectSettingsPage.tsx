import { useNavigate, useParams } from 'react-router'
import type { ProjectData } from '../../api'
import { PageTabs, useTabParam, type TabDef } from '../../components/Settings'
import { Empty, ListSkeleton } from '../../components/ui'
import GitLabSettings from '../../features/gitlab/GitLabSettings'
import { CustomersTab } from '../../features/support/CustomersTab'
import { ExportSection } from '../../features/transfer/ProjectTransfer'
import { useProject, useProjectEvents } from '../../hooks'
import { errorText, useT } from '../../i18n'
import { canManageRole } from '../../lib/roles'
import { DangerZone, GeneralTab } from './GeneralTab'
import { LanesTab } from './LanesTab'
import { MembersTab } from './MembersTab'
import { LabelsTab } from './LabelsTab'
import { TypesTab } from './TypesTab'
import { VersionsTab } from './VersionsTab'

/** Remount per project so form state never leaks across projects. */
export default function ProjectSettingsRoute() {
  const { key = '' } = useParams()
  return <ProjectSettings key={key.toUpperCase()} />
}

function ProjectSettings() {
  const { key = '' } = useParams()
  const projectKey = key.toUpperCase()
  const t = useT()
  const navigate = useNavigate()
  const project = useProject(projectKey)
  useProjectEvents(projectKey, () => navigate('/'))

  if (project.isError) return <div className="page"><Empty>{errorText(t, project.error)}</Empty></div>
  if (!project.data) return <ListSkeleton />
  const data = project.data

  return (
    <div className="page page-narrow">
      <header className="page-head">
        <div className="page-head-main">
          <div className="crumb">{data.project.name}</div>
          <h1>{t('nav.settings')}</h1>
        </div>
      </header>
      <SettingsTabs data={data} canManage={canManageRole(data.project.role)} />
    </div>
  )
}

type SettingsTab = 'general' | 'lanes' | 'versions' | 'types' | 'labels' | 'members' | 'customers' | 'integrations'

function SettingsTabs({ data, canManage }: { data: ProjectData; canManage: boolean }) {
  const t = useT()
  const tabs: TabDef<SettingsTab>[] = [
    { id: 'general', label: t('settings.general') },
    { id: 'lanes', label: t('settings.lanes') },
    { id: 'versions', label: t('version.title') },
    { id: 'types', label: t('type.title') },
    { id: 'labels', label: t('label.title') },
    { id: 'members', label: t('settings.members') },
    ...(data.project.is_support ? [{ id: 'customers' as const, label: t('support.tab') }] : []),
    { id: 'integrations', label: t('settings.integrations') },
  ]
  const [tab, setTab] = useTabParam(tabs)
  return (
    <>
      <PageTabs tabs={tabs} current={tab} onChange={setTab} />
      {!canManage && <div className="note">{t('settings.noPermission')}</div>}
      {tab === 'general' && <><GeneralTab data={data} canManage={canManage} />{canManage && <ExportSection projectKey={data.project.key} />}<DangerZone data={data} /></>}
      {tab === 'lanes' && <LanesTab data={data} canManage={canManage} />}
      {tab === 'versions' && <VersionsTab data={data} />}
      {tab === 'types' && <TypesTab data={data} />}
      {tab === 'labels' && <LabelsTab data={data} />}
      {tab === 'members' && <MembersTab data={data} canManage={canManage} />}
      {tab === 'customers' && <CustomersTab data={data} canManage={canManage} />}
      {tab === 'integrations' && <GitLabSettings data={data} canManage={canManage} />}
    </>
  )
}
