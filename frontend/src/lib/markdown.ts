// Pure helpers for rendering user Markdown (no React).

/** Only our own attachment URLs are rendered as images (the CSP blocks everything else anyway). */
export function isAttachmentImage(src: string) {
  return /^\/api\/attachments\/\d+(\?inline=1)?$/.test(src)
}

/** Render @username bold — but never inside fenced code blocks or inline code spans. */
export function highlightMentions(text: string) {
  return text
    .split(/(```[\s\S]*?(?:```|$)|`[^`\n]*`)/g)
    .map((part, i) => (i % 2 === 1 ? part : part.replace(/(^|[^\w@`*])@([a-zA-Z0-9_.-]{2,32})/g, (_m, pre: string, name: string) => `${pre}**@${name}**`)))
    .join('')
}
