import { useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import type { SearchHit } from '../../api'
import { TypeIcon } from '../issue/Types'
import { useSearch } from '../../hooks'
import { useT } from '../../i18n'
import { Avatar, IconSearch, Modal, PriorityIcon, StatusDot } from '../ui'

/** Debounce for search-as-you-type. */
const DEBOUNCE_MS = 160

/** ⌘/Ctrl+K issue search across all visible projects (arrow keys + Enter). */
export function SearchModal({ onClose }: { onClose: () => void }) {
  const t = useT()
  const navigate = useNavigate()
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
  const go = (i: SearchHit) => {
    onClose()
    navigate(`/i/${i.key}`)
  }
  return (
    <Modal title={t('app.search')} onClose={onClose} width={640}>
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
            <TypeIcon icon={i.type_icon ?? undefined} color={i.type_color ?? undefined} title={i.type_name ?? undefined} keepSpace />
            <span className="search-main">
              <span className="search-line">
                <span className="issue-key">{i.key}</span>
                <span className="search-title">{i.title}</span>
              </span>
              <SearchMeta hit={i} />
              {i.snippet && <span className="search-snippet">{i.snippet}</span>}
            </span>
            <span className="search-side">
              <PriorityIcon p={i.priority} />
              <span className="search-status" title={i.status}><StatusDot tone={i.status_tone} /><span>{i.status}</span></span>
              {i.assignee_name ? <Avatar id={i.assignee_id} name={i.assignee_name} size={20} /> : <span className="search-noassignee" aria-hidden />}
            </span>
          </button>
        ))}
      </div>
    </Modal>
  )
}

/** Second line of a hit: type, project, and epic or parent. */
function SearchMeta({ hit }: { hit: SearchHit }) {
  const parts = [hit.type_name, hit.project_name, hit.epic_title ? `⚡ ${hit.epic_title}` : hit.parent_key ? `↳ ${hit.parent_key}` : null].filter(Boolean)
  return (
    <span className="search-meta">{parts.join(' · ')}</span>
  )
}
