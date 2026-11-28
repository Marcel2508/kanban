import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useLocation, useNavigate } from 'react-router'
import { IconChevronLeft, IconChevronRight, IconDownload, IconExternal, IconFile, IconX } from '../../components/ui'
import { relativeTime, useLang, useT } from '../../i18n'
import { formatSize } from '../../lib/format'
import './attachments.css'
import { registerViewer, type ViewerItem, type ViewerRequest } from './viewer'

const TEXT_LIMIT = 512 * 1024

/**
 * Full-screen viewer for attachments (images, video, audio, text; PDFs and other files get an
 * open/download card). Mounted once in the layout and opened with openViewer(). Opening pushes a
 * history entry, so the phone's back gesture closes the viewer instead of leaving the page.
 */
export function AttachmentViewerHost() {
  const [req, setReq] = useState<ViewerRequest | null>(null)
  const location = useLocation()
  const navigate = useNavigate()
  const pushed = useRef(false) // our history entry is the current one

  useEffect(() => registerViewer((r) => {
    setReq(r)
    pushed.current = false
    navigate({ pathname: location.pathname, search: location.search }, { state: { ...(location.state ?? {}), viewer: true } })
  }), [navigate, location])

  // Back (gesture, button) leaves our history entry: close.
  const onViewerEntry = !!(location.state as { viewer?: boolean } | null)?.viewer
  useEffect(() => {
    if (!req) return
    if (onViewerEntry) pushed.current = true
    else if (pushed.current) { pushed.current = false; setReq(null) }
  }, [onViewerEntry, req])

  if (!req) return null
  const close = () => {
    if (pushed.current) navigate(-1) // the effect above then clears req
    else setReq(null)
  }
  return <Viewer req={req} onIndex={(index) => setReq({ ...req, index })} onClose={close} />
}

function Viewer({ req, onIndex, onClose }: { req: ViewerRequest; onIndex: (i: number) => void; onClose: () => void }) {
  const t = useT()
  const lang = useLang()
  const { items, index } = req
  const item = items[index]
  const many = items.length > 1
  const go = (d: number) => many && onIndex((index + d + items.length) % items.length)
  const closeBtn = useRef<HTMLButtonElement>(null)

  useEffect(() => { closeBtn.current?.focus({ preventScroll: true }) }, [])

  // Capture phase + stopPropagation: Escape must not also close the issue panel underneath.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose()
      else if (e.key === 'ArrowLeft') go(-1)
      else if (e.key === 'ArrowRight') go(1)
      else return
      e.preventDefault()
      e.stopPropagation()
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  })

  // Horizontal swipe on the stage switches between attachments (not on media controls).
  const start = useRef<{ x: number; y: number } | null>(null)
  const onPointerDown = (e: React.PointerEvent) => {
    if ((e.target as HTMLElement).closest('video, audio, pre, a, button')) return
    start.current = { x: e.clientX, y: e.clientY }
  }
  const onPointerUp = (e: React.PointerEvent) => {
    const s = start.current
    start.current = null
    if (!s) return
    const dx = e.clientX - s.x
    const dy = e.clientY - s.y
    if (Math.abs(dx) > 50 && Math.abs(dx) > Math.abs(dy) * 1.5) go(dx < 0 ? 1 : -1)
    else if (Math.abs(dx) < 6 && Math.abs(dy) < 6 && e.target === e.currentTarget) onClose() // tap on the dark area
  }

  const meta = [item.size != null ? formatSize(item.size) : '', item.author ?? '', item.createdAt ? relativeTime(item.createdAt, lang) : ''].filter(Boolean).join(' · ')

  return createPortal(
    <div className="viewer" role="dialog" aria-modal aria-label={item.filename}>
      <div className="viewer-bar">
        <div className="viewer-title">
          <strong title={item.filename}>{item.filename}</strong>
          {(meta || many) && <span>{meta}{meta && many ? ' · ' : ''}{many ? t('viewer.counter', { n: index + 1, total: items.length }) : ''}</span>}
        </div>
        {item.kind !== 'file' && (
          <a className="viewer-btn" href={item.url} target="_blank" rel="noreferrer" title={t('viewer.openTab')} aria-label={t('viewer.openTab')}><IconExternal /></a>
        )}
        <a className="viewer-btn" href={item.downloadUrl} download={item.filename} title={t('viewer.download')} aria-label={t('viewer.download')}><IconDownload /></a>
        <button ref={closeBtn} className="viewer-btn" onClick={onClose} title={t('viewer.close')} aria-label={t('viewer.close')}><IconX /></button>
      </div>
      <div className="viewer-stage" onPointerDown={onPointerDown} onPointerUp={onPointerUp}>
        <Preview key={item.url} item={item} />
      </div>
      {many && (
        <>
          <button className="viewer-nav prev" onClick={() => go(-1)} aria-label={t('viewer.prev')}><IconChevronLeft size={22} /></button>
          <button className="viewer-nav next" onClick={() => go(1)} aria-label={t('viewer.next')}><IconChevronRight size={22} /></button>
        </>
      )}
    </div>,
    document.body,
  )
}

function Preview({ item }: { item: ViewerItem }) {
  const t = useT()
  const [failed, setFailed] = useState(false)
  if (failed) return <FileCard item={item} note={item.kind === 'image' ? t('viewer.loadError') : t('viewer.playError')} />
  switch (item.kind) {
    case 'image':
      return <img className="viewer-media" src={item.url} alt={item.filename} onError={() => setFailed(true)} draggable={false} />
    case 'video':
      return <video className="viewer-media" src={item.url} controls playsInline preload="metadata" onError={() => setFailed(true)} />
    case 'audio':
      return <audio className="viewer-audio" src={item.url} controls preload="metadata" onError={() => setFailed(true)} />
    case 'text':
      return <TextPreview item={item} />
    case 'pdf':
      return <FileCard item={item} note={t('viewer.pdfHint')} open />
    default:
      return <FileCard item={item} note={t('viewer.noPreview')} />
  }
}

function TextPreview({ item }: { item: ViewerItem }) {
  const t = useT()
  const [state, setState] = useState<{ text?: string; cut?: boolean; error?: boolean }>({})
  useEffect(() => {
    const ctl = new AbortController()
    fetch(item.url, { signal: ctl.signal, credentials: 'same-origin' })
      .then((r) => { if (!r.ok) throw new Error(String(r.status)); return r.text() })
      .then((s) => setState({ text: s.slice(0, TEXT_LIMIT), cut: s.length > TEXT_LIMIT }))
      .catch((e) => { if (!ctl.signal.aborted) setState({ error: !!e }) })
    return () => ctl.abort()
  }, [item.url])
  if (state.error) return <FileCard item={item} note={t('viewer.loadError')} />
  if (state.text == null) return <div className="viewer-loading" aria-busy />
  return (
    <div className="viewer-text">
      <pre>{state.text}</pre>
      {state.cut && <p className="viewer-note">{t('viewer.textTruncated')}</p>}
    </div>
  )
}

function FileCard({ item, note, open }: { item: ViewerItem; note: string; open?: boolean }) {
  const t = useT()
  return (
    <div className="viewer-card">
      <div className="viewer-card-icon"><IconFile /></div>
      <strong>{item.filename}</strong>
      {item.size != null && <span className="viewer-note">{formatSize(item.size)}</span>}
      <p className="viewer-note">{note}</p>
      <div className="viewer-card-actions">
        {open && <a className="btn btn-primary" href={item.url} target="_blank" rel="noreferrer"><IconExternal /> {t('viewer.open')}</a>}
        <a className={`btn ${open ? '' : 'btn-primary'}`} href={item.downloadUrl} download={item.filename}><IconDownload /> {t('viewer.download')}</a>
      </div>
    </div>
  )
}
