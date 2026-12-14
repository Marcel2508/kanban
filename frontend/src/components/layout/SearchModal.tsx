import { useEffect, useRef, useState, type ReactNode } from 'react'
import type { SearchHit } from '../../api'
import { TypeIcon } from '../issue/Types'
import { useOpenIssue, useSearch } from '../../hooks'
import { useT } from '../../i18n'
import { issueClickProps } from '../../lib/issueLink'
import { Avatar, IconSearch, Modal, PriorityIcon, StatusDot } from '../ui'

/** Debounce for search-as-you-type. */
const DEBOUNCE_MS = 160
/** The search API rejects longer queries (400 too_long). */
export const MAX_QUERY = 200

/** ⌘/Ctrl+K issue search across all visible projects (arrow keys + Enter). */
export function SearchModal({ onClose }: { onClose: () => void }) {
  const t = useT()
  const openIssue = useOpenIssue()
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
    openIssue(i.key)
  }
  const listId = 'search-hits'
  const optionId = (i: SearchHit) => `search-hit-${i.id}`
  // sel may point past the hits (arrow keys before they arrived, a shorter refetch): clamp it.
  const cur = Math.max(0, Math.min(sel, items.length - 1))
  const active = items[cur]
  // Keep the keyboard selection in view (the list scrolls; jsdom has no scrollIntoView).
  useEffect(() => {
    if (active) document.getElementById(optionId(active))?.scrollIntoView?.({ block: 'nearest' })
  }, [active])
  return (
    <Modal title={t('app.search')} onClose={onClose} width={780}>
      <div className="filter-search search-field">
        <IconSearch />
        <input
          ref={inputRef}
          className="input input-lg"
          role="combobox"
          aria-label={t('app.search')}
          aria-expanded={items.length > 0}
          aria-controls={listId}
          aria-autocomplete="list"
          aria-activedescendant={active ? optionId(active) : undefined}
          autoCapitalize="none" autoCorrect="off" spellCheck={false}
          enterKeyHint="search"
          value={q}
          maxLength={MAX_QUERY}
          placeholder={t('app.search')}
          onChange={(e) => { setQ(e.target.value.slice(0, MAX_QUERY)); setSel(0) }}
          onKeyDown={(e) => {
            if (e.key === 'ArrowDown') { e.preventDefault(); setSel(Math.max(0, Math.min(cur + 1, items.length - 1))) }
            if (e.key === 'ArrowUp') { e.preventDefault(); setSel(Math.max(cur - 1, 0)) }
            if (e.key === 'Enter' && active) go(active)
            // A search query is cheap to retype: Escape closes the dialog right away (elsewhere it only leaves the field).
            if (e.key === 'Escape' && !e.nativeEvent.isComposing) { e.preventDefault(); onClose() }
          }}
        />
      </div>
      {debounced.length >= 2 && res.isSuccess && items.length === 0 ? (
        // outside the listbox (it may only hold options); announced as a status
        <div className="search-results"><div className="muted pad" role="status">{t('app.noResults')}</div></div>
      ) : (
        <div className="search-results" id={listId} role="listbox" aria-label={t('app.search')}>
          {items.map((i, idx) => (
            <button
              key={i.id}
              id={optionId(i)}
              type="button"
              role="option"
              aria-selected={idx === cur}
              aria-label={label(i)}
              tabIndex={-1}
              className={`search-item ${idx === cur ? 'sel' : ''} ${i.status_tone === 'done' ? 'done' : ''}`}
              // mousemove, not mouseenter: rows scrolled under a resting pointer must not steal the keyboard selection
              onMouseMove={() => idx !== cur && setSel(idx)}
              {...issueClickProps(i.key, () => go(i))}
            >
              <span className="search-icons" aria-hidden>
                <TypeIcon icon={i.type_icon ?? undefined} color={i.type_color ?? undefined} title={i.type_name ?? undefined} keepSpace />
                <PriorityIcon p={i.priority} />
              </span>
              <span className="search-title"><Marked text={i.title} q={debounced} /></span>
              <span className="search-side" aria-hidden>
                <span className="search-status" title={i.status}><StatusDot tone={i.status_tone} /><span>{i.status}</span></span>
                {i.assignee_name ? <Avatar id={i.assignee_id} name={i.assignee_name} size={22} /> : <span className="search-noassignee" />}
              </span>
              <SearchMeta hit={i} q={debounced} project={manyProjects} />
              {i.snippet && <span className="search-snippet"><Marked text={i.snippet} q={debounced} /></span>}
            </button>
          ))}
        </div>
      )}
    </Modal>
  )

  /** What a screen reader announces for a hit (type, status, priority and assignee are icons on screen). */
  function label(i: SearchHit) {
    return [
      `${i.key} ${i.title}`, i.status, i.type_name, t(`prio.${i.priority}`), i.assignee_name ?? t('issue.unassigned'),
      i.epic_title ? `${t('issue.epic')}: ${i.epic_title}` : i.parent_key ? `${t('issue.parent')}: ${i.parent_key}` : null,
      manyProjects ? i.project_name : null, i.snippet,
    ].filter(Boolean).join(', ')
  }
}

/** Second line of a hit: the key, the epic or parent, and the project (only when the hits come from several
 * projects). The type is the icon; the description match, if any, gets its own line below. */
function SearchMeta({ hit, q, project }: { hit: SearchHit; q: string; project: boolean }) {
  const context = hit.epic_title ? `⚡ ${hit.epic_title}` : hit.parent_key ? `↳ ${hit.parent_key}` : null
  return (
    <span className="search-meta">
      <span className="issue-key"><Marked text={hit.key} q={q} /></span>
      {context && <span className="search-ctx">{context}</span>}
      {project && <span className="search-project">{hit.project_name}</span>}
    </span>
  )
}

const WORD_CHAR_START = /^[\p{L}\p{N}]/u
const WORD_CHAR_END = /[\p{L}\p{N}]$/u

/** The text with every match of q highlighted: case-insensitive, at word starts (as the search matches), no overlaps. */
function Marked({ text, q }: { text: string; q: string }) {
  const lower = text.toLowerCase()
  // Offsets in lower must be offsets in text: a few characters (e.g. "İ") grow when lower-cased.
  if (q.length < 2 || lower.length !== text.length) return <>{text}</>
  const needle = q.toLowerCase()
  // Like the search itself: a match starts a word, unless the query starts with punctuation ("#12").
  const anywhere = !WORD_CHAR_START.test(needle)
  const out: ReactNode[] = []
  let from = 0
  for (let at = lower.indexOf(needle); at >= 0; ) {
    if (!anywhere && WORD_CHAR_END.test(lower.slice(Math.max(0, at - 2), at))) {
      at = lower.indexOf(needle, at + 1) // inside a word ("the" in "whether")
      continue
    }
    if (at > from) out.push(text.slice(from, at))
    out.push(<mark key={at}>{text.slice(at, at + needle.length)}</mark>)
    from = at + needle.length
    at = lower.indexOf(needle, from)
  }
  out.push(text.slice(from))
  return <>{out}</>
}
