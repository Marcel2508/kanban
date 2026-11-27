import NotificationBell from '../features/notifications/NotificationBell'
import { useNotificationStream } from '../features/notifications/api'
import { useEffect, useRef, useState } from 'react'
import { NavLink, Outlet, useLocation, useMatch, useNavigate, useSearchParams } from 'react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { get, post, type Issue } from '../api'
import { useMeData } from '../hooks'
import { useT } from '../i18n'
import IssuePanel from './IssuePanel'
import { DialogHost } from './Dialog'
import { Brand } from '../features/theme/Brand'
import { useTheme } from '../features/theme/api'
import { Picker } from './Picker'
import { Avatar, IconBoard, IconChevronDown, IconGear, IconKeyboard, IconList, IconLogout, IconMenu, IconSearch, IconShield, IconUser, isMac, isTypingEvent, Modal, PriorityIcon } from './ui'

export default function Layout() {
  const t = useT()
  const me = useMeData()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const location = useLocation()
  const match = useMatch('/p/:key/*')
  const [params, setParams] = useSearchParams()
  const [searchOpen, setSearchOpen] = useState(false)
  const [helpOpen, setHelpOpen] = useState(false)
  const [navOpen, setNavOpen] = useState(false)
  const gPressed = useRef(0)
  const theme = useTheme()
  useNotificationStream(theme.data?.app_name ?? me.app_name)

  const routeKey = match?.params.key?.toUpperCase()
  useEffect(() => {
    if (routeKey) localStorage.setItem('lastProject', routeKey)
  }, [routeKey])
  useEffect(() => setNavOpen(false), [location.pathname])

  const fallbackKey = localStorage.getItem('lastProject')
  const def = me.projects.find((p) => p.id === me.user.default_project_id) ?? me.projects[0]
  const current =
    me.projects.find((p) => p.key === routeKey) ??
    me.projects.find((p) => p.key === fallbackKey) ??
    def

  useEffect(() => {
    const h = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setSearchOpen(true)
        return
      }
      // Never fire single-key shortcuts while typing (inputs, textareas, pickers, IME).
      if (e.metaKey || e.ctrlKey || e.altKey || e.defaultPrevented || isTypingEvent(e)) {
        gPressed.current = 0
        return
      }
      if (document.querySelector('.modal-backdrop, .menu')) return
      const key = e.key
      if (Date.now() - gPressed.current < 900 && current) {
        gPressed.current = 0
        const dest = key === 'b' ? 'board' : key === 'l' ? 'backlog' : key === 's' ? 'settings' : null
        if (dest) { e.preventDefault(); navigate(`/p/${current.key}/${dest}`) }
        return
      }
      if (key === 'g') { gPressed.current = Date.now(); return }
      if (key === 'c') { e.preventDefault(); window.dispatchEvent(new CustomEvent('kanban:create')) }
      else if (key === '/') {
        const input = document.querySelector<HTMLInputElement>('[data-filter-input]')
        if (input) { e.preventDefault(); input.focus() }
      } else if (key === '?') { e.preventDefault(); setHelpOpen(true) }
    }
    window.addEventListener('keydown', h)
    return () => window.removeEventListener('keydown', h)
  }, [current, navigate])

  const openIssue = params.get('issue')
  const closeIssue = () => {
    const next = new URLSearchParams(params)
    next.delete('issue')
    setParams(next, { replace: true })
  }

  const logout = async () => {
    await post('/auth/logout')
    qc.clear()
    window.location.href = '/'
  }

  const switchProject = (key: string) => {
    const section = match?.params['*']?.split('/')[0] || 'board'
    navigate(`/p/${key}/${['board', 'backlog', 'settings'].includes(section) ? section : 'board'}`)
  }

  const mod = isMac ? '⌘' : 'Ctrl'

  return (
    <div className="app">
      <header className="mobile-bar">
        <button className="icon-btn" aria-label={t('nav.menu')} onClick={() => setNavOpen(true)}><IconMenu /></button>
        <div className="brand">
          {current ? <><span className="project-badge project-badge-sm">{current.key.slice(0, 2)}</span><span>{current.name}</span></> : <Brand size={22} />}
        </div>
        <NotificationBell variant="mobile" />
        <button className="icon-btn" aria-label={t('app.search')} onClick={() => setSearchOpen(true)}><IconSearch /></button>
      </header>
      {navOpen && <div className="drawer-backdrop" onClick={() => setNavOpen(false)} />}

      <aside className={`sidebar ${navOpen ? 'open' : ''}`}>
        <div className="brand">
          <Brand size={24} />
          <NotificationBell variant="sidebar" />
        </div>

        <button className="search-trigger" onClick={() => setSearchOpen(true)}>
          <IconSearch />
          <span>{t('app.search')}</span>
          <kbd>{mod}</kbd><kbd>K</kbd>
        </button>

        {me.projects.length > 0 && current && (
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
                icon: <span className="project-badge project-badge-sm">{p.key.slice(0, 2)}</span>,
              }))}
            >
              <span className="project-badge">{current.key.slice(0, 2)}</span>
              <span className="project-name">{current.name}</span>
              <span className="caret"><IconChevronDown /></span>
            </Picker>
            <nav className="side-nav">
              <NavLink to={`/p/${current.key}/board`}><IconBoard />{t('nav.board')}<span className="nav-kbd"><kbd>G</kbd><kbd>B</kbd></span></NavLink>
              <NavLink to={`/p/${current.key}/backlog`}><IconList />{t('nav.backlog')}<span className="nav-kbd"><kbd>G</kbd><kbd>L</kbd></span></NavLink>
              <NavLink to={`/p/${current.key}/settings`}><IconGear />{t('nav.settings')}<span className="nav-kbd"><kbd>G</kbd><kbd>S</kbd></span></NavLink>
            </nav>
          </>
        )}

        <div className="side-spacer" />

        <nav className="side-nav">
          {me.user.is_admin && <NavLink to="/admin"><IconShield />{t('nav.admin')}</NavLink>}
          <NavLink to="/profile"><IconUser />{t('nav.profile')}</NavLink>
          <button onClick={() => setHelpOpen(true)}><IconKeyboard />{t('nav.shortcuts')}<span className="nav-kbd" style={{ display: 'inline-flex' }}><kbd>?</kbd></span></button>
          <button onClick={logout}><IconLogout />{t('auth.logout')}</button>
        </nav>
        <div className="side-user">
          <Avatar id={me.user.id} name={me.user.name} size={30} />
          <div>
            <div className="side-user-name">{me.user.name}</div>
            <div className="side-user-mail">@{me.user.username}</div>
          </div>
        </div>
      </aside>

      <main className="main">
        <Outlet />
      </main>

      {openIssue && <IssuePanel key={openIssue} issueKey={openIssue} onClose={closeIssue} />}
      {searchOpen && <SearchModal onClose={() => setSearchOpen(false)} />}
      {helpOpen && <ShortcutsModal onClose={() => setHelpOpen(false)} />}
      <DialogHost />
    </div>
  )
}

function ShortcutsModal({ onClose }: { onClose: () => void }) {
  const t = useT()
  const mod = isMac ? '⌘' : 'Ctrl'
  const rows: [string, React.ReactNode][] = [
    [t('sc.new'), <kbd>C</kbd>],
    [t('sc.search'), <><kbd>{mod}</kbd><kbd>K</kbd></>],
    [t('sc.filter'), <kbd>/</kbd>],
    [t('sc.goBoard'), <><kbd>G</kbd><span className="then">{t('sc.then')}</span><kbd>B</kbd></>],
    [t('sc.goBacklog'), <><kbd>G</kbd><span className="then">{t('sc.then')}</span><kbd>L</kbd></>],
    [t('sc.goSettings'), <><kbd>G</kbd><span className="then">{t('sc.then')}</span><kbd>S</kbd></>],
    [t('sc.send'), <><kbd>{mod}</kbd><kbd>↵</kbd></>],
    [t('sc.close'), <kbd>Esc</kbd>],
    [t('sc.help'), <kbd>?</kbd>],
  ]
  return (
    <Modal title={t('sc.title')} onClose={onClose} width={460}>
      <table className="shortcuts">
        <tbody>
          {rows.map(([label, keys]) => <tr key={label}><td>{label}</td><td>{keys}</td></tr>)}
        </tbody>
      </table>
    </Modal>
  )
}

function SearchModal({ onClose }: { onClose: () => void }) {
  const t = useT()
  const navigate = useNavigate()
  const [q, setQ] = useState('')
  const [debounced, setDebounced] = useState('')
  const [sel, setSel] = useState(0)
  const inputRef = useRef<HTMLInputElement>(null)
  useEffect(() => {
    const id = setTimeout(() => setDebounced(q.trim()), 160)
    return () => clearTimeout(id)
  }, [q])
  useEffect(() => inputRef.current?.focus(), [])
  const res = useQuery({
    queryKey: ['search', debounced],
    queryFn: () => get<Issue[]>(`/search?q=${encodeURIComponent(debounced)}`),
    enabled: debounced.length >= 2,
  })
  const items = res.data ?? []
  const go = (i: Issue) => {
    onClose()
    navigate(`/i/${i.key}`)
  }
  return (
    <Modal title={t('app.search')} onClose={onClose} width={640}>
      <div className="filter-search" style={{ width: '100%' }}>
        <IconSearch />
        <input
          ref={inputRef}
          className="input input-lg"
          style={{ paddingLeft: 34, borderRadius: 10, width: '100%' }}
          value={q}
          placeholder={t('app.search')}
          onChange={(e) => { setQ(e.target.value); setSel(0) }}
          onKeyDown={(e) => {
            if (e.key === 'ArrowDown') { e.preventDefault(); setSel((s) => Math.min(s + 1, items.length - 1)) }
            if (e.key === 'ArrowUp') { e.preventDefault(); setSel((s) => Math.max(s - 1, 0)) }
            if (e.key === 'Enter' && items[sel]) go(items[sel])
          }}
        />
      </div>
      <div className="search-results">
        {debounced.length >= 2 && res.isSuccess && items.length === 0 && <div className="muted pad">{t('app.noResults')}</div>}
        {items.map((i, idx) => (
          <button key={i.id} className={`search-item ${idx === sel ? 'sel' : ''}`} onMouseEnter={() => setSel(idx)} onClick={() => go(i)}>
            <PriorityIcon p={i.priority} />
            <span className="issue-key">{i.key}</span>
            <span className="search-title">{i.title}</span>
          </button>
        ))}
      </div>
    </Modal>
  )
}
