import { api, type Attachment } from '../../api'
import { attachmentMarkdown, hasPlaceholder, replacePlaceholder, stripPlaceholders } from './markdown'

/**
 * Uploads files that were pasted before the issue existed (create dialog) and swaps their
 * placeholders for attachment Markdown. Files whose placeholder was deleted are skipped.
 * On failure the placeholders are removed and `failed` is set.
 */
export async function flushDeferredUploads(issueKey: string, text: string, pending: Map<string, File>): Promise<{ text: string; failed: boolean }> {
  const items = [...pending.entries()].filter(([token]) => hasPlaceholder(text, token))
  if (items.length === 0) return { text: stripPlaceholders(text), failed: false }
  try {
    const form = new FormData()
    items.forEach(([, file]) => form.append('file', file, file.name || 'image.png'))
    const created = await api<Attachment[]>(`/issues/${issueKey}/attachments`, { method: 'POST', form })
    let next = text
    items.forEach(([token], i) => {
      next = replacePlaceholder(next, token, created[i] ? attachmentMarkdown(created[i]) : '')
    })
    return { text: stripPlaceholders(next), failed: false }
  } catch {
    return { text: stripPlaceholders(text), failed: true }
  }
}
