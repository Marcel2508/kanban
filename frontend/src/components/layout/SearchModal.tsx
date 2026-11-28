import { useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import type { Issue } from '../../api'
import { useSearch } from '../../hooks'
import { useT } from '../../i18n'
import { IconSearch, Modal, PriorityIcon } from '../ui'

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
  const go = (i: Issue) => {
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
