import { createContext, useContext, useMemo } from 'react'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { useT } from '../../i18n'
import { markdownImageItem, openViewer } from '../../features/attachments/viewer'
import { useProjectKeys } from '../../hooks/queries'
import { issueKeyOfHref, projectOfKey, remarkIssueKeys } from '../../lib/issueKeys'
import { highlightMentions, isAttachmentImage } from '../../lib/markdown'
import { childrenAre, IssueRef } from '../issue/IssueRef'

const NO_PROJECTS: ReadonlySet<string> = new Set()

// Minimal hast shape for the plugin below (avoids a dependency on @types/hast).
type HastNode = { type: string; tagName?: string; properties?: Record<string, unknown>; children?: HastNode[] }

/** Numbers GFM task checkboxes in document order (data-task-index), StrictMode-safe. */
function rehypeTaskIndex() {
  return (tree: HastNode) => {
    let i = 0
    const walk = (n: HastNode) => {
      if (n.type === 'element' && n.tagName === 'input' && n.properties?.type === 'checkbox') {
        n.properties.dataTaskIndex = i++
      }
      n.children?.forEach(walk)
    }
    walk(tree)
  }
}

/**
 * Markdown below this provider renders what a customer sees: issue keys stay plain text, and in the
 * portal ('portal') attachment links go to the portal's download, which checks what the customer
 * may see. The team's preview ('preview') keeps the team's download links.
 */
export const PortalMarkdown = createContext<'portal' | 'preview' | false>(false)

/** The portal address of an attachment link (/api/attachments/12?inline=1 → /api/portal/…). */
export const portalAttachmentURL = (src: string) => src.replace(/^\/api\/attachments\//, '/api/portal/attachments/')

/**
 * Renders user Markdown safely (no raw HTML, safe URL protocols via react-markdown's default
 * urlTransform). With `onToggleTask`, GFM checkboxes are clickable; the callback receives the
 * index in document order (matching findTasks in features/editor/markdown.ts). Issue keys of projects the
 * user can see (WEB-42) and links to their issues open the issue like a search hit; `preview` (an
 * editor's preview) opens them in a new tab instead, so the draft stays.
 */
export function Markdown({ text, onToggleTask, preview }: { text: string; onToggleTask?: (index: number, checked: boolean) => void; preview?: boolean }) {
  const t = useT()
  const portal = useContext(PortalMarkdown)
  const teamProjects = useProjectKeys()
  const projects = portal ? NO_PROJECTS : teamProjects
  const remarkPlugins = useMemo(() => [remarkGfm, remarkIssueKeys(projects)], [projects])
  return (
    <div className="md">
      <ReactMarkdown
        remarkPlugins={remarkPlugins}
        rehypePlugins={[rehypeTaskIndex]}
        components={{
          a: ({ href, children }) => {
            const key = issueKeyOfHref(href, window.location.origin)
            if (key && projects.has(projectOfKey(key))) {
              // a pasted link to one of our issues reads as its key
              return <IssueRef issueKey={key} newTab={preview}>{childrenAre(children, href) ? undefined : children}</IssueRef>
            }
            return <a href={portal === 'portal' && href ? portalAttachmentURL(href) : href} target="_blank" rel="noopener noreferrer">{children}</a>
          },
          img: ({ src, alt }) => {
            const raw = typeof src === 'string' ? src : ''
            const s = portal === 'portal' && isAttachmentImage(raw) ? portalAttachmentURL(raw) : raw
            if (!s) return <span className="md-img-pending">{alt}</span>
            if (!isAttachmentImage(raw)) {
              return <a href={s} target="_blank" rel="noopener noreferrer" className="md-img-external" title={t('editor.externalImage')}>{alt || s}</a>
            }
            return (
              <a href={s} target="_blank" rel="noopener noreferrer" className="md-img-link" title={t('editor.openImage')} onClick={(e) => {
                e.stopPropagation()
                if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return
                if (openViewer([markdownImageItem(s, alt ?? '')])) e.preventDefault()
              }}>
                <img src={s} alt={alt ?? ''} loading="lazy" className="md-img" />
              </a>
            )
          },
          input: ({ type, checked, node }) => {
            if (type !== 'checkbox') return null
            const idx = Number((node?.properties as Record<string, unknown> | undefined)?.dataTaskIndex)
            const toggle = onToggleTask && Number.isFinite(idx) ? onToggleTask : undefined
            return (
              <input
                type="checkbox"
                className="md-task"
                checked={!!checked}
                disabled={!toggle}
                aria-label={t('editor.toggleTask')}
                onClick={(e) => e.stopPropagation()}
                onChange={(e) => toggle?.(idx, e.target.checked)}
              />
            )
          },
        }}
      >
        {highlightMentions(text)}
      </ReactMarkdown>
    </div>
  )
}
