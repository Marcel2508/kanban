import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { qk, uploadAttachments, type Attachment, type Member } from '../../api'
import { Markdown } from '../../components/markdown/Markdown'
import { Avatar, toast } from '../../components/ui'
import { useMeData } from '../../hooks'
import { errorText, useT } from '../../i18n'
import { isMac, modKeyLabel } from '../../lib/keyboard'
import {
  attachmentMarkdown, continueList, indentLines, insertLink, insertText, replacePlaceholder, stripPlaceholders,
  toggleLinePrefix, uploadPlaceholder, wrap, type Edit, type LinePrefix,
} from './markdown'
import './editor.css'

/** Where pasted/dropped files go. */
export type UploadTarget =
  | { issueKey: string } // upload immediately as attachment of this issue
  | { defer: (token: string, file: File) => void } // keep for later (e.g. create dialog)
  | { send: (files: { file: File; name: string }[]) => Promise<Attachment[]> } // upload elsewhere (customer portal)

interface Props {
  value: string
  onChange: (v: string) => void
  /** Ctrl/⌘+Enter. Ignored while uploads are running. */
  onSubmit?: () => void
  /** Escape (when no popup is open). Without it Escape just leaves the field. */
  onCancel?: () => void
  members?: Member[]
  placeholder?: string
  autoFocus?: boolean
  minRows?: number
  maxRows?: number
  upload?: UploadTarget
  /** Right side of the footer (buttons). */
  actions?: ReactNode
  onUploadingChange?: (n: number) => void
  ariaLabel?: string
  variant?: 'boxed' | 'plain'
  mono?: boolean
  /** for people who don't know Markdown (customer portal): bold, list, link and files only, no syntax hints or preview */
  simple?: boolean
  /** the toolbar's "attach file" button (pasting and dropping files work either way) */
  attachButton?: boolean
}

/** Unique token that ties an upload placeholder in the text to its file. */
const newToken = () => Math.random().toString(36).slice(2, 10) + Date.now().toString(36)

export default function MarkdownEditor({
  value, onChange, onSubmit, onCancel, members = [], placeholder, autoFocus, minRows = 3, maxRows = 18,
  upload, actions, onUploadingChange, ariaLabel, variant = 'boxed', mono = false, simple = false,
  attachButton = true,
}: Props) {
  const t = useT()
  const me = useMeData()
  const qc = useQueryClient()
  const ref = useRef<HTMLTextAreaElement>(null)
  const toolbarRef = useRef<HTMLDivElement>(null)
  // The toolbar is one Tab stop (after the text); the arrow keys move inside it (roving tabindex).
  useLayoutEffect(() => {
    const items = toolbarItems(toolbarRef.current)
    const current = items.find((b) => b.tabIndex === 0) ?? items[0]
    for (const b of items) b.tabIndex = b === current ? 0 : -1
  })
  const onToolbarKey = (e: React.KeyboardEvent) => {
    const items = toolbarItems(toolbarRef.current)
    const at = items.indexOf(document.activeElement as HTMLButtonElement)
    if (at < 0) return
    const next = e.key === 'ArrowRight' ? (at + 1) % items.length : e.key === 'ArrowLeft' ? (at - 1 + items.length) % items.length
      : e.key === 'Home' ? 0 : e.key === 'End' ? items.length - 1 : -1
    if (next < 0) return
    e.preventDefault()
    for (const b of items) b.tabIndex = -1
    items[next].tabIndex = 0
    items[next].focus()
  }
  const fileInput = useRef<HTMLInputElement>(null)
  const latest = useRef(value)
  latest.current = value
  const [mode, setMode] = useState<'write' | 'preview'>('write')
  const [uploading, setUploading] = useState(0)
  const [dragOver, setDragOver] = useState(false)
  const [query, setQuery] = useState<{ start: number; text: string } | null>(null)
  const [sel, setSel] = useState(0)
  // Selection to restore after React re-rendered a programmatic change (fallback path only).
  const pendingSel = useRef<[number, number] | null>(null)
  useLayoutEffect(() => {
    if (pendingSel.current && ref.current) {
      ref.current.setSelectionRange(pendingSel.current[0], pendingSel.current[1])
      pendingSel.current = null
    }
  })

  useEffect(() => onUploadingChange?.(uploading), [uploading, onUploadingChange])
  // After sending (value cleared) go back to writing.
  useEffect(() => { if (value === '') setMode('write') }, [value])

  // ---------- applying edits (keeps the browser's undo stack where possible) ----------

  const apply = (e: Edit) => {
    const el = ref.current
    const old = latest.current
    if (el && document.activeElement !== el) el.focus()
    let done = false
    if (el) {
      let p = 0
      while (p < old.length && p < e.value.length && old[p] === e.value[p]) p++
      let s = 0
      while (s < old.length - p && s < e.value.length - p && old[old.length - 1 - s] === e.value[e.value.length - 1 - s]) s++
      el.setSelectionRange(p, old.length - s)
      try {
        done = document.execCommand('insertText', false, e.value.slice(p, e.value.length - s))
      } catch {
        done = false
      }
      if (done && el.value !== e.value) done = false
    }
    latest.current = e.value
    if (done && el) {
      // The DOM already holds the new text: restore the selection synchronously.
      el.setSelectionRange(e.start, e.end)
    } else {
      pendingSel.current = [e.start, e.end]
      onChange(e.value)
    }
  }

  const selection = (): [number, number] => {
    const el = ref.current
    return el ? [el.selectionStart, el.selectionEnd] : [latest.current.length, latest.current.length]
  }

  const cmd = {
    bold: () => { const [s, e] = selection(); apply(wrap(latest.current, s, e, '**', '**', t('editor.boldPlaceholder'))) },
    italic: () => { const [s, e] = selection(); apply(wrap(latest.current, s, e, '_', '_', t('editor.italicPlaceholder'))) },
    code: () => {
      const [s, e] = selection()
      const v = latest.current
      if (v.slice(s, e).includes('\n')) apply(wrap(v, s, e, '```\n', '\n```', ''))
      else apply(wrap(v, s, e, '`', '`', t('editor.codePlaceholder')))
    },
    link: () => { const [s, e] = selection(); apply(insertLink(latest.current, s, e, t('editor.linkLabel'))) },
    prefix: (k: LinePrefix) => { const [s, e] = selection(); apply(toggleLinePrefix(latest.current, s, e, k)) },
  }

  // ---------- uploads ----------

  const uploadFiles = async (files: File[]) => {
    if (!files.length) return
    if (!upload) return
    const limit = me.max_upload_mb * 1024 * 1024
    const tooBig = files.find((f) => f.size > limit)
    if (tooBig) { toast(`${tooBig.name}: ${t('err.too_large')} (max ${me.max_upload_mb} MB)`, 'err'); return }
    const items = files.map((f) => ({ file: f, token: newToken(), name: f.name || 'image.png' }))
    const [s, e] = selection()
    apply(insertText(latest.current, s, e, items.map((i) => uploadPlaceholder(i.name, i.token)).join('\n'), true))

    if ('defer' in upload) {
      items.forEach((i) => upload.defer(i.token, i.file))
      return
    }
    setUploading((n) => n + items.length)
    try {
      const files = items.map((i) => ({ file: i.file, name: i.name }))
      const created = 'send' in upload ? await upload.send(files) : await uploadAttachments(upload.issueKey, files)
      let next = latest.current
      items.forEach((i, idx) => {
        const a = created[idx]
        next = replacePlaceholder(next, i.token, a ? attachmentMarkdown(a) : '')
      })
      latest.current = next
      onChange(next)
      if ('issueKey' in upload) qc.invalidateQueries({ queryKey: qk.issue(upload.issueKey) })
    } catch (err) {
      const next = stripPlaceholders(latest.current)
      latest.current = next
      onChange(next)
      toast(t('editor.uploadFailed', { m: errorText(t, err) }), 'err')
    } finally {
      setUploading((n) => n - items.length)
    }
  }

  // ---------- mentions ----------

  const matches = useMemo(() => {
    if (!query) return []
    const q = query.text.toLowerCase()
    return members.filter((m) => m.is_active && (m.username.toLowerCase().startsWith(q) || m.name.toLowerCase().includes(q))).slice(0, 6)
  }, [query, members])

  const detect = (text: string, caret: number) => {
    if (!members.length) return
    const m = /(^|[^\w@])@([a-zA-Z0-9_.-]{0,32})$/.exec(text.slice(0, caret))
    if (m) {
      setQuery({ start: caret - m[2].length - 1, text: m[2] })
      setSel(0)
    } else setQuery(null)
  }

  // Open the suggestions above the field when there is no room below it: on phones the
  // composer sits at the bottom of the panel and the keyboard covers the lower screen.
  const mentionOpen = !!query && matches.length > 0
  const [mentionUp, setMentionUp] = useState(false)
  useLayoutEffect(() => {
    if (!mentionOpen || !ref.current) return
    const r = ref.current.getBoundingClientRect()
    const viewportBottom = window.visualViewport ? window.visualViewport.offsetTop + window.visualViewport.height : window.innerHeight
    setMentionUp(viewportBottom - r.bottom < 220 && r.top > viewportBottom - r.bottom)
  }, [mentionOpen])

  const pick = (m: Member) => {
    if (!query) return
    const [caret] = selection()
    const v = latest.current
    const insert = '@' + m.username + ' '
    const next = v.slice(0, query.start) + insert + v.slice(caret)
    const pos = query.start + insert.length
    setQuery(null)
    apply({ value: next, start: pos, end: pos })
  }

  // ---------- keyboard ----------

  const onKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing) return
    if (query && matches.length > 0) {
      if (e.key === 'ArrowDown') { e.preventDefault(); setSel((s) => (s + 1) % matches.length); return }
      if (e.key === 'ArrowUp') { e.preventDefault(); setSel((s) => (s - 1 + matches.length) % matches.length); return }
      if (e.key === 'Enter' || e.key === 'Tab') { e.preventDefault(); pick(matches[sel]); return }
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); setQuery(null); return }
    }
    const mod = e.metaKey || e.ctrlKey
    if (mod && e.key === 'Enter') {
      e.preventDefault()
      if (uploading === 0) onSubmit?.()
      return
    }
    if (mod && !e.shiftKey && !e.altKey) {
      const k = e.key.toLowerCase()
      if (k === 'b') { e.preventDefault(); cmd.bold(); return }
      if (k === 'i') { e.preventDefault(); cmd.italic(); return }
      if (k === 'k') { e.preventDefault(); e.stopPropagation(); cmd.link(); return }
      if (k === 'e') { e.preventDefault(); cmd.code(); return }
    }
    if (e.key === 'Enter' && !e.shiftKey && !mod && !e.altKey) {
      const [s, en] = selection()
      if (s === en) {
        const r = continueList(latest.current, s)
        if (r) { e.preventDefault(); apply(r); return }
      }
    }
    if (e.key === 'Tab' && !mod && !e.altKey) {
      const [s, en] = selection()
      const r = indentLines(latest.current, s, en, e.shiftKey)
      if (r) { e.preventDefault(); apply(r); return }
    }
    if (e.key === 'Escape' && onCancel) {
      e.preventDefault()
      e.stopPropagation()
      onCancel()
    }
  }

  const lines = value.split('\n').length
  const rows = Math.min(Math.max(lines + 1, minRows), maxRows)
  const deferredPending = !!upload && 'defer' in upload && value.includes('](uploading:')
  const uploadHint = deferredPending
    ? t('editor.uploadPending')
    : upload ? t('editor.hint', { mod: modKeyLabel }) : t('editor.hintNoUpload')
  const tb = (label: string, shortcut: string | null, onClick: () => void, icon: ReactNode) => (
    <button
      type="button"
      className="mde-btn"
      title={shortcut ? `${label} (${shortcut})` : label}
      aria-label={label}
      disabled={mode === 'preview'}
      onMouseDown={(e) => e.preventDefault()}
      onClick={onClick}
    >
      {icon}
    </button>
  )
  const modKey = isMac ? '⌘' : 'Ctrl+'

  return (
    <div
      className={`mde ${variant === 'boxed' ? 'composer' : 'mde-plain'} ${dragOver ? 'mde-drop' : ''}`}
      onDragOver={(e) => {
        if (!upload || mode === 'preview' || !Array.from(e.dataTransfer.types).includes('Files')) return
        e.preventDefault()
        e.stopPropagation()
        setDragOver(true)
      }}
      onDragLeave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node)) setDragOver(false) }}
      onDrop={(e) => {
        if (!upload || !e.dataTransfer.files.length) return
        e.preventDefault()
        e.stopPropagation()
        setDragOver(false)
        setMode('write')
        uploadFiles(Array.from(e.dataTransfer.files))
      }}
    >
      {mode === 'write' ? (
        <div className="mention-wrap">
          <textarea
            ref={ref}
            className={`input mde-input ${mono ? 'mono-ish' : ''}`}
            rows={rows}
            value={value}
            autoFocus={autoFocus}
            placeholder={placeholder}
            aria-label={ariaLabel ?? placeholder}
            onChange={(e) => { latest.current = e.target.value; onChange(e.target.value); detect(e.target.value, e.target.selectionStart) }}
            onClick={(e) => detect(latest.current, (e.target as HTMLTextAreaElement).selectionStart)}
            onBlur={() => setTimeout(() => setQuery(null), 150)}
            onKeyDown={onKeyDown}
            onPaste={(e) => {
              if (!upload) return
              const files = Array.from(e.clipboardData.files)
              if (!files.length) return
              // Screenshots arrive as files only; copied files from the OS also carry their name as text.
              const hasImage = files.some((f) => f.type.startsWith('image/'))
              if (!hasImage && e.clipboardData.getData('text/plain')) return
              e.preventDefault()
              uploadFiles(files)
            }}
          />
          {mentionOpen && (
            <div className={`mention-pop ${mentionUp ? 'up' : ''}`}>
              {matches.map((m, i) => (
                <button type="button" key={m.user_id} className={i === sel ? 'sel' : ''} onMouseDown={(e) => { e.preventDefault(); pick(m) }}>
                  <Avatar id={m.user_id} name={m.name} size={20} />
                  <span>{m.name}</span>
                  <span className="muted small">@{m.username}</span>
                </button>
              ))}
            </div>
          )}
        </div>
      ) : (
        <div className="mde-preview" style={{ minHeight: `${minRows * 1.6 + 1}em` }}>
          {value.trim() ? <Markdown text={value} preview /> : <p className="muted small">{t('editor.nothingToPreview')}</p>}
        </div>
      )}

      {/* After the text field in the DOM (Tab goes from the title straight into the text), shown above it via CSS order. */}
      <div className="mde-toolbar" role="toolbar" aria-label={t('editor.toolbar')} ref={toolbarRef} onKeyDown={onToolbarKey}>
        {tb(t('editor.bold'), `${modKey}B`, cmd.bold, <b>B</b>)}
        {!simple && tb(t('editor.italic'), `${modKey}I`, cmd.italic, <i>I</i>)}
        {!simple && tb(t('editor.code'), `${modKey}E`, cmd.code, <Ico d="M5.5 4.5 2 8l3.5 3.5M10.5 4.5 14 8l-3.5 3.5" />)}
        {tb(t('editor.link'), `${modKey}K`, cmd.link, <Ico d="M6.5 9.5l3-3M7 4.5l1-1a2.8 2.8 0 014 4l-1 1M9 11.5l-1 1a2.8 2.8 0 01-4-4l1-1" />)}
        <span className="mde-sep" />
        {tb(t('editor.bullet'), null, () => cmd.prefix('bullet'), <Ico d="M6 4h7.5M6 8h7.5M6 12h7.5" dots />)}
        {!simple && tb(t('editor.numbered'), null, () => cmd.prefix('numbered'), <span className="mde-num">1.</span>)}
        {!simple && tb(t('editor.checklist'), null, () => cmd.prefix('task'), <Ico d="M2.5 3.5h4v4h-4zM3.5 5.5l1 1 1.5-2M8.5 5.5h5M2.5 9.5h4v4h-4zM8.5 11.5h5" />)}
        {!simple && tb(t('editor.quote'), null, () => cmd.prefix('quote'), <Ico d="M3 4v8M6.5 5.5h7M6.5 8h7M6.5 10.5h5" />)}
        {upload && attachButton && (
          <>
            <span className="mde-sep" />
            {tb(t('editor.attach'), null, () => fileInput.current?.click(), <Ico d="M10.5 5L6 9.5a1.4 1.4 0 002 2L13 6.5a2.8 2.8 0 00-4-4L4 7.5a4.2 4.2 0 006 6l4-4" />)}
            <input ref={fileInput} type="file" multiple hidden onChange={(e) => { if (e.target.files) uploadFiles(Array.from(e.target.files)); e.target.value = '' }} />
          </>
        )}
        <span className="mde-spacer" />
        {!simple && <div className="mde-tabs" role="tablist">
          <button type="button" role="tab" aria-selected={mode === 'write'} className={mode === 'write' ? 'on' : ''} onClick={() => { setMode('write'); requestAnimationFrame(() => ref.current?.focus()) }}>{t('editor.write')}</button>
          <button type="button" role="tab" aria-selected={mode === 'preview'} className={mode === 'preview' ? 'on' : ''} onClick={() => setMode('preview')}>{t('editor.preview')}</button>
        </div>}
      </div>

      <div className="composer-foot">
        <span className="muted small mde-hint">
          {uploading > 0 ? <span className="mde-busy">{t('editor.uploading', { n: uploading })}</span> : simple ? null : uploadHint}
        </span>
        {actions && <span className="row-gap mde-actions">{actions}</span>}
      </div>
    </div>
  )
}

function Ico({ d, dots }: { d: string; dots?: boolean }) {
  return (
    <svg viewBox="0 0 16 16" width="15" height="15" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
      <path d={d} />
      {dots && <><circle cx="3" cy="4" r=".7" fill="currentColor" /><circle cx="3" cy="8" r=".7" fill="currentColor" /><circle cx="3" cy="12" r=".7" fill="currentColor" /></>}
    </svg>
  )
}

/** The enabled buttons of the toolbar, in order. */
function toolbarItems(el: HTMLElement | null): HTMLButtonElement[] {
  return el ? Array.from(el.querySelectorAll<HTMLButtonElement>('button:not(:disabled)')) : []
}
