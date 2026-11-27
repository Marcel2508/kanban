/** Plain-text preview of a Markdown comment for notification lists (no raw syntax). */
export function markdownPreview(md: string, max = 220): string {
  let s = md
    .replace(/```[\s\S]*?```/g, ' … ') // fenced code
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, (_m, alt: string) => `🖼 ${alt || ''}`.trim()) // images
    .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1') // links
    .replace(/^\s*[-*+]\s+\[[xX]\]\s+/gm, '☑ ') // done task
    .replace(/^\s*[-*+]\s+\[ \]\s+/gm, '☐ ') // open task
    .replace(/^\s*[-*+]\s+/gm, '• ') // bullets
    .replace(/^\s*\d+[.)]\s+/gm, '• ') // numbered
    .replace(/^\s{0,3}#{1,6}\s+/gm, '') // headings
    .replace(/^\s{0,3}>\s?/gm, '') // quotes
    .replace(/(\*\*|__)(.+?)\1/g, '$2') // bold
    .replace(/(^|[^\w*])[*_](\S[^*_]*?)[*_](?=[^\w*]|$)/g, '$1$2') // italic
    .replace(/~~(.+?)~~/g, '$1')
    .replace(/`([^`]+)`/g, '$1')
  s = s.split('\n').map((l) => l.trim()).filter(Boolean).join('  ')
  return s.length > max ? s.slice(0, max - 1).trimEnd() + '…' : s
}
