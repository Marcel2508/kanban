// Attachment viewer: what can be previewed and a tiny open() API for the host component
// (same pattern as confirmDialog: any component can open the viewer without prop drilling).

import { attachmentUrl, isPreviewImage, type Attachment } from '../../api'

export type ViewerKind = 'image' | 'video' | 'audio' | 'pdf' | 'text' | 'file'

// Keep in sync with inlineSafe in backend/internal/issues/attachments.go: only these types are
// served inline, everything else is always a download.
const VIDEO = new Set(['video/mp4', 'video/webm', 'video/quicktime'])
const AUDIO = new Set(['audio/mpeg', 'audio/mp4', 'audio/ogg', 'audio/wav', 'audio/webm', 'audio/aac'])

/** How the viewer shows a file of this MIME type. */
export function viewerKind(mime: string): ViewerKind {
  if (isPreviewImage(mime)) return 'image'
  if (VIDEO.has(mime)) return 'video'
  if (AUDIO.has(mime)) return 'audio'
  if (mime === 'application/pdf') return 'pdf'
  if (mime === 'text/plain') return 'text'
  return 'file'
}

export interface ViewerItem {
  filename: string
  kind: ViewerKind
  /** inline URL used for the preview and "open in new tab" */
  url: string
  /** URL that downloads the file (Content-Disposition: attachment) */
  downloadUrl: string
  size?: number
  createdAt?: string
  author?: string
}

export function attachmentItem(a: Attachment): ViewerItem {
  const kind = viewerKind(a.mime)
  return {
    filename: a.filename,
    kind,
    url: attachmentUrl(a, kind !== 'file'),
    downloadUrl: attachmentUrl(a),
    size: a.size,
    createdAt: a.created_at,
    author: a.user_name || undefined,
  }
}

/** An image embedded in Markdown (src points at an attachment, usually with ?inline=1). */
export function markdownImageItem(src: string, alt: string): ViewerItem {
  return { filename: alt || src.split('/').pop()?.split('?')[0] || 'image', kind: 'image', url: src, downloadUrl: src.replace(/[?&]inline=1\b/, '') }
}

export interface ViewerRequest {
  items: ViewerItem[]
  index: number
}

let push: ((r: ViewerRequest) => void) | null = null

/** Registers the mounted host (AttachmentViewerHost); returns the unregister function. */
export function registerViewer(fn: (r: ViewerRequest) => void) {
  push = fn
  return () => { if (push === fn) push = null }
}

/** Opens the viewer; false when no host is mounted (the caller then falls back to a plain link). */
export function openViewer(items: ViewerItem[], index = 0): boolean {
  if (!push || items.length === 0) return false
  push({ items, index: Math.max(0, Math.min(index, items.length - 1)) })
  return true
}
