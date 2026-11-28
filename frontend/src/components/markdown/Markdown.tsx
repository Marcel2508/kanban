import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { useT } from '../../i18n'
import { markdownImageItem, openViewer } from '../../features/attachments/viewer'
import { highlightMentions, isAttachmentImage } from '../../lib/markdown'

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
 * Renders user Markdown safely (no raw HTML, safe URL protocols via react-markdown's default
 * urlTransform). With `onToggleTask`, GFM checkboxes are clickable; the callback receives the
 * index in document order (matching findTasks in features/editor/markdown.ts).
 */
export function Markdown({ text, onToggleTask }: { text: string; onToggleTask?: (index: number, checked: boolean) => void }) {
  const t = useT()
  return (
    <div className="md">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        rehypePlugins={[rehypeTaskIndex]}
        components={{
          a: ({ href, children }) => <a href={href} target="_blank" rel="noopener noreferrer">{children}</a>,
          img: ({ src, alt }) => {
            const s = typeof src === 'string' ? src : ''
            if (!s) return <span className="md-img-pending">{alt}</span>
            if (!isAttachmentImage(s)) {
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
