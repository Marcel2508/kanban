import { NavLink, useNavigate } from 'react-router'
import type { Me, Project } from '../../api'
import NotificationBell from '../../features/notifications/NotificationBell'
import { Brand } from '../../features/theme/Brand'
import { useT } from '../../i18n'
import { projectBadge } from '../../lib/format'
import { modKeyLabel } from '../../lib/keyboard'
import { Picker } from '../Picker'
import { Avatar, IconBoard, IconChevronDown, IconGear, IconKeyboard, IconList, IconLogout, IconSearch, IconShield, IconUser } from '../ui'
import { LangSwitch } from './LangSwitch'
import { ColorModeSwitch } from '../../features/theme/ColorModeSwitch'
import { IconRoadmap } from '../../features/roadmap/parts'
import { SourceLink } from './SourceLink'

const SECTIONS = ['board', 'backlog', 'roadmap', 'settings']

interface Props {
  me: Me
  current: Project | undefined
  section: string
  open: boolean
  onSearch: () => void
  onHelp: () => void
  onLogout: () => void
}

/** Left navigation: brand + bell, search, project switcher, project nav, account nav, user, source link. */
export function Sidebar({ me, current, section, open, onSearch, onHelp, onLogout }: Props) {
  const t = useT()
  const navigate = useNavigate()
  const switchProject = (key: string) => navigate(`/p/${key}/${SECTIONS.includes(section) ? section : 'board'}`)

  return (
    <aside className={`sidebar ${open ? 'open' : ''}`}>
      <div className="brand">
        <Brand size={24} />
        <NotificationBell variant="sidebar" />
      </div>

      <button className="search-trigger" onClick={onSearch}>
        <IconSearch />
        <span>{t('app.search')}</span>
        <kbd>{modKeyLabel}</kbd><kbd>K</kbd>
      </button>

      {current && (
        <>
          <div className="side-label">{t('nav.projects')}</div>
          <Picker
            className="project-trigger"
            ariaLabel={t('nav.switchProject')}
            searchable={me.projects.length > 6}
            width={260}
            value={current.key}
            onChange={switchProject}
            options={me.projects.map((p) => ({
              value: p.key,
              label: p.name,
              hint: p.key,
              icon: <span className="project-badge project-badge-sm">{projectBadge(p.key)}</span>,
            }))}
          >
            <span className="project-badge">{projectBadge(current.key)}</span>
            <span className="project-name">{current.name}</span>
            <span className="caret"><IconChevronDown /></span>
          </Picker>
          <nav className="side-nav">
            <NavLink to={`/p/${current.key}/board`}><IconBoard />{t('nav.board')}<span className="nav-kbd"><kbd>G</kbd><kbd>B</kbd></span></NavLink>
            <NavLink to={`/p/${current.key}/backlog`}><IconList />{t('nav.backlog')}<span className="nav-kbd"><kbd>G</kbd><kbd>L</kbd></span></NavLink>
            <NavLink to={`/p/${current.key}/roadmap`}><IconRoadmap />{t('roadmap.nav')}<span className="nav-kbd"><kbd>G</kbd><kbd>R</kbd></span></NavLink>
            <NavLink to={`/p/${current.key}/settings`}><IconGear />{t('nav.settings')}<span className="nav-kbd"><kbd>G</kbd><kbd>S</kbd></span></NavLink>
          </nav>
        </>
      )}

      <div className="side-spacer" />

      <nav className="side-nav">
        {me.user.is_admin && <NavLink to="/admin"><IconShield />{t('nav.admin')}</NavLink>}
        <NavLink to="/profile"><IconUser />{t('nav.profile')}</NavLink>
        <button className="nav-shortcuts" onClick={onHelp}><IconKeyboard />{t('nav.shortcuts')}<span className="nav-kbd" style={{ display: 'inline-flex' }}><kbd>?</kbd></span></button>
        <button onClick={onLogout}><IconLogout />{t('auth.logout')}</button>
      </nav>
      <div className="side-user">
        <Avatar id={me.user.id} name={me.user.name} size={30} />
        <div>
          <div className="side-user-name">{me.user.name}</div>
          <div className="side-user-mail">@{me.user.username}</div>
        </div>
        <ColorModeSwitch />
      </div>
      <div className="side-foot">
        <SourceLink short />
        <LangSwitch signedIn />
      </div>
    </aside>
  )
}
