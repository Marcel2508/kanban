import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useLocation, useNavigate } from 'react-router'
import type { SearchHit } from '../../api'
import { TypeIcon } from '../issue/Types'
import { useSearch } from '../../hooks'
import { useT } from '../../i18n'
import { issueHere } from '../../lib/issueLink'
import { Avatar, IconSearch, Modal, PriorityIcon, StatusDot } from '../ui'

/** Debounce for search-as-you-type. */
const DEBOUNCE_MS = 160

/** ⌘/Ctrl+K issue search across all visible projects (arrow keys + Enter). */
export function SearchModal({ onClose }: { onClose: () => void }) {
  const t = useT()
  const navigate = useNavigate()
  const location = useLocation()
  const [q, setQ] = useState('')
  const [debounced, setDebounced] = useState('')
  const [sel, setSel] = useState(0)
  const inputRef = useRef<HTMLInputElement>(null)
  useEffect(() => {
    const id = setTimeout(() => setDebounced(q.trim()), DEBOUNCE_MS)
    return () => clearTimeout(id)
  }, [q])
  useEffect(() => inputRef.current?.focus(), [])
  const res = useSearch(debounced)
  const items = res.data ?? []
  // The project name only helps when the hits come from several projects.
  const manyProjects = new Set(items.map((i) => i.project_id)).size > 1
  const go = (i: SearchHit) => {
    onClose()
    navigate(issueHere(location.pathname, location.search, i.key) ?? `/i/${i.key}`)
  }
  return (
    <Modal title={t('app.search')} onClose={onClose} width={780}>
      <div className="filter-search search-field">
        <IconSearch />
        <input
          ref={inputRef}
          className="input input-lg"
          autoCapitalize="none" autoCorrect="off" spellCheck={false}
          enterKeyHint="search"
          value={q}
          placeholder={t('app.search')}
          onChange={(e) => { setQ(e.target.value); setSel(0) }}
          onKeyDown={(e) => {
            if (e.key === 'ArrowDown') { e.preventDefault(); setSel((s) => Math.min(s + 1, items.length - 1)) }
            if (e.key === 'ArrowUp') { e.preventDefault(); setSel((s) => Math.max(s - 1, 0)) }
            const hit = items[sel]
            if (e.key === 'Enter' && hit) go(hit)
          }}
        />
      </div>
      <div className="search-results">
        {debounced.length >= 2 && res.isSuccess && items.length === 0 && <div className="muted pad">{t('app.noResults')}</div>}
        {items.map((i, idx) => (
          <button key={i.id} className={`search-item ${idx === sel ? 'sel' : ''} ${i.status_tone === 'done' ? 'done' : ''}`} onMouseEnter={() => setSel(idx)} onClick={() => go(i)}>
            <span className="search-icons">
              <TypeIcon icon={i.type_icon ?? undefined} color={i.type_color ?? undefined} title={i.type_name ?? undefined} keepSpace />
              <PriorityIcon p={i.priority} />
            </span>
            <span className="search-main">
              <span className="search-line">
                <span className="issue-key">{i.key}</span>
                <span className="search-title"><Marked text={i.title} q={debounced} /></span>
              </span>
              <SearchMeta hit={i} q={debounced} project={manyProjects} />
            </span>
            <span className="search-side">
              <span className="search-status" title={i.status}><StatusDot tone={i.status_tone} /><span>{i.status}</span></span>
              {i.assignee_name ? <Avatar id={i.assignee_id} name={i.assignee_name} size={20} /> : <span className="search-noassignee" aria-hidden />}
            </span>
          </button>
        ))}
      </div>
    </Modal>
  )
}

/** Second line of a hit (only when there is something to say): epic or parent, the project (hits from
 * several projects) and, when only the description matched, the text around the match. The type is the icon. */
function SearchMeta({ hit, q, project }: { hit: SearchHit; q: string; project: boolean }) {
  const parts = [hit.epic_title ? `⚡ ${hit.epic_title}` : hit.parent_key ? `↳ ${hit.parent_key}` : null, project ? hit.project_name : null].filter(Boolean)
  if (parts.length === 0 && !hit.snippet) return null
  return (
    <span className="search-meta">
      {parts.join(' · ')}
      {hit.snippet && <span className="search-snippet">{parts.length > 0 && ' — '}<Marked text={hit.snippet} q={q} /></span>}
    </span>
  )
}

/** The text with every occurrence of q highlighted. */
function Marked({ text, q }: { text: string; q: string }) {
  if (q.length < 2) return <>{text}</>
  const lower = text.toLowerCase()
  const needle = q.toLowerCase()
  const out: ReactNode[] = []
  let from = 0
  for (let at = lower.indexOf(needle); at >= 0; at = lower.indexOf(needle, at + needle.length)) {
    if (at > from) out.push(text.slice(from, at))
    out.push(<mark key={at}>{text.slice(at, at + needle.length)}</mark>)
    from = at + needle.length
  }
  out.push(text.slice(from))
  return <>{out}</>
}
