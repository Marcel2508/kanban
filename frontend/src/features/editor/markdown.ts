// Pure Markdown text helpers for the editor (no DOM). Unit-tested in markdown.test.ts.

/** Result of an edit: new text plus the selection to restore. */
export interface Edit {
  value: string
  start: number
  end: number
}

// ---------- task lists ----------

// List item marker (optionally inside blockquotes) followed by a GFM task box and whitespace.
// GFM requires content after the box: '- [ ] ' alone is not a task.
const TASK_RE = /^((?:[ \t]*>[ \t]?)*[ \t]*(?:[-*+]|\d{1,9}[.)])[ \t]+)\[([ xX])\](?=[ \t]+\S)/
const FENCE_RE = /^[ \t]{0,3}(`{3,}|~{3,})/

/**
 * Finds GFM task list checkboxes in document order, skipping fenced code blocks.
 * Returns the offset of the character inside the brackets (" " or "x").
 */
export function findTasks(src: string): { offset: number; checked: boolean }[] {
  const out: { offset: number; checked: boolean }[] = []
  let fence: string | null = null
  let pos = 0
  for (const line of src.split('\n')) {
    const f = FENCE_RE.exec(line)
    if (fence) {
      if (f && f[1][0] === fence[0] && f[1].length >= fence.length && line.trim() === f[1]) fence = null
    } else if (f) {
      fence = f[1]
    } else {
      const m = TASK_RE.exec(line)
      if (m) out.push({ offset: pos + m[1].length + 1, checked: m[2] !== ' ' })
    }
    pos += line.length + 1
  }
  return out
}

/** Sets the index-th task checkbox (document order) to `checked`. Unknown index → unchanged. */
export function setTask(src: string, index: number, checked: boolean): string {
  const t = findTasks(src)[index]
  if (!t) return src
  return src.slice(0, t.offset) + (checked ? 'x' : ' ') + src.slice(t.offset + 1)
}

// ---------- lists ----------

const LIST_RE = /^([ \t]*(?:>[ \t]?)*[ \t]*)(?:([-*+])|(\d{1,9})([.)]))([ \t]+)(\[[ xX]\][ \t]+)?/
const QUOTE_RE = /^([ \t]*(?:>[ \t]?)+)/

function lineBounds(value: string, pos: number): [number, number] {
  const start = value.lastIndexOf('\n', pos - 1) + 1
  let end = value.indexOf('\n', pos)
  if (end < 0) end = value.length
  return [start, end]
}

/**
 * Enter inside a list item / checklist / quote: continue it on the next line.
 * On an empty item the marker is removed instead (ends the list). Returns null when
 * the caret is not in a list line (let the browser insert a plain newline).
 */
export function continueList(value: string, caret: number): Edit | null {
  const [ls, le] = lineBounds(value, caret)
  const line = value.slice(ls, le)
  const m = LIST_RE.exec(line)
  if (m) {
    const prefixLen = m[0].length
    if (caret < ls + prefixLen) return null
    if (line.slice(prefixLen).trim() === '') {
      // empty item → drop marker, keep indentation/quote
      const next = value.slice(0, ls) + m[1] + value.slice(le)
      const c = ls + m[1].length
      return { value: next, start: c, end: c }
    }
    const marker = m[2] ?? `${Number(m[3]) + 1}${m[4]}`
    const prefix = m[1] + marker + m[5] + (m[6] ? '[ ] ' : '')
    const next = value.slice(0, caret) + '\n' + prefix + value.slice(caret)
    const c = caret + 1 + prefix.length
    return { value: next, start: c, end: c }
  }
  const q = QUOTE_RE.exec(line)
  if (q) {
    if (caret < ls + q[1].length) return null
    if (line.slice(q[1].length).trim() === '') {
      const next = value.slice(0, ls) + value.slice(le)
      return { value: next, start: ls, end: ls }
    }
    const next = value.slice(0, caret) + '\n' + q[1] + value.slice(caret)
    const c = caret + 1 + q[1].length
    return { value: next, start: c, end: c }
  }
  return null
}

/** Tab / Shift+Tab on list lines: indent or outdent every selected line by two spaces. */
export function indentLines(value: string, start: number, end: number, outdent: boolean): Edit | null {
  const [ls] = lineBounds(value, start)
  const [, le] = lineBounds(value, Math.max(end, start))
  const block = value.slice(ls, le)
  const lines = block.split('\n')
  if (!lines.some((l) => LIST_RE.test(l))) return null
  let delta0 = 0
  let total = 0
  const out = lines.map((l, i) => {
    if (outdent) {
      const n = l.startsWith('  ') ? 2 : l.startsWith(' ') || l.startsWith('\t') ? 1 : 0
      if (i === 0) delta0 = -n
      total -= n
      return l.slice(n)
    }
    if (i === 0) delta0 = 2
    total += 2
    return '  ' + l
  })
  const next = value.slice(0, ls) + out.join('\n') + value.slice(le)
  return { value: next, start: Math.max(ls, start + delta0), end: Math.max(ls, end + total) }
}

// ---------- toolbar transforms ----------

/** Wraps the selection (or a placeholder) with `before`/`after`; unwraps when already wrapped. */
export function wrap(value: string, start: number, end: number, before: string, after: string, placeholder: string): Edit {
  const sel = value.slice(start, end)
  if (sel && value.slice(start - before.length, start) === before && value.slice(end, end + after.length) === after) {
    const next = value.slice(0, start - before.length) + sel + value.slice(end + after.length)
    return { value: next, start: start - before.length, end: end - before.length }
  }
  const text = sel || placeholder
  const next = value.slice(0, start) + before + text + after + value.slice(end)
  return { value: next, start: start + before.length, end: start + before.length + text.length }
}

export type LinePrefix = 'bullet' | 'numbered' | 'task' | 'quote'

const PREFIX_RE: Record<LinePrefix, RegExp> = {
  bullet: /^(\s*)[-*+][ \t]+(?!\[[ xX]\])/,
  numbered: /^(\s*)\d{1,9}[.)][ \t]+/,
  task: /^(\s*)[-*+][ \t]+\[[ xX]\][ \t]+/,
  quote: /^(\s*)>[ \t]?/,
}

/**
 * Toggles a line prefix on all selected lines: adds it (replacing another list marker)
 * or removes it when every non-empty line already has it.
 */
export function toggleLinePrefix(value: string, start: number, end: number, kind: LinePrefix): Edit {
  const [ls] = lineBounds(value, start)
  const [, le] = lineBounds(value, Math.max(end, start))
  const lines = value.slice(ls, le).split('\n')
  const nonEmpty = lines.filter((l) => l.trim() !== '')
  const all = nonEmpty.length > 0 && nonEmpty.every((l) => PREFIX_RE[kind].test(l))
  let n = 0
  const out = lines.map((l) => {
    if (all) return l.replace(PREFIX_RE[kind], '$1')
    if (l.trim() === '' && lines.length > 1) return l
    const bare = l.replace(PREFIX_RE.task, '$1').replace(PREFIX_RE.bullet, '$1').replace(PREFIX_RE.numbered, '$1').replace(PREFIX_RE.quote, '$1')
    const indent = /^\s*/.exec(bare)![0]
    n++
    const marker = kind === 'bullet' ? '- ' : kind === 'numbered' ? `${n}. ` : kind === 'task' ? '- [ ] ' : '> '
    return indent + marker + bare.slice(indent.length)
  })
  const block = out.join('\n')
  const next = value.slice(0, ls) + block + value.slice(le)
  const single = lines.length === 1 && start === end
  if (single) {
    const c = ls + block.length
    return { value: next, start: c, end: c }
  }
  return { value: next, start: ls, end: ls + block.length }
}

/** Inserts a Markdown link; selected text becomes the label, a selected URL becomes the target. */
export function insertLink(value: string, start: number, end: number, labelPlaceholder: string): Edit {
  const sel = value.slice(start, end)
  if (/^https?:\/\/\S+$/.test(sel)) {
    const snippet = `[${labelPlaceholder}](${sel})`
    return { value: value.slice(0, start) + snippet + value.slice(end), start: start + 1, end: start + 1 + labelPlaceholder.length }
  }
  const label = sel || labelPlaceholder
  const snippet = `[${label}](https://)`
  const urlStart = start + label.length + 3
  return { value: value.slice(0, start) + snippet + value.slice(end), start: sel ? urlStart : start + 1, end: sel ? urlStart + 8 : start + 1 + label.length }
}

/** Inserts text at the selection, on its own line when `block` is set. */
export function insertText(value: string, start: number, end: number, text: string, block = false): Edit {
  let ins = text
  if (block) {
    if (start > 0 && value[start - 1] !== '\n') ins = '\n' + ins
    if (end < value.length && value[end] !== '\n') ins = ins + '\n'
  }
  const next = value.slice(0, start) + ins + value.slice(end)
  const c = start + ins.length
  return { value: next, start: c, end: c }
}

// ---------- attachments ----------

/** Markdown for an uploaded attachment: inline image for raster images, link otherwise. */
export function attachmentMarkdown(a: { id: number; filename: string; mime: string }): string {
  const label = a.filename.replace(/[[\]\\]/g, '').trim() || 'file'
  const inlineImage = a.mime.startsWith('image/') && a.mime !== 'image/svg+xml'
  return inlineImage ? `![${label}](/api/attachments/${a.id}?inline=1)` : `[${label}](/api/attachments/${a.id})`
}

/** Placeholder shown while a file uploads; unique so it can be replaced later. */
export function uploadPlaceholder(name: string, token: string): string {
  return `![⏳ ${name.replace(/[[\]\\]/g, '')}](uploading:${token})`
}

const escapeRe = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

/** Replaces the upload placeholder with `token` (anywhere in the text) by `replacement`. */
export function replacePlaceholder(text: string, token: string, replacement: string): string {
  return text.replace(new RegExp(`!\\[[^\\]\\n]*\\]\\(uploading:${escapeRe(token)}\\)`, 'g'), () => replacement)
}

/** True while the text still contains the placeholder for `token`. */
export function hasPlaceholder(text: string, token: string): boolean {
  return text.includes(`](uploading:${token})`)
}

/** Removes any leftover upload placeholders (e.g. after a failed upload). */
export function stripPlaceholders(text: string): string {
  return text.replace(/!\[[^\]\n]*\]\(uploading:[A-Za-z0-9_-]+\)\n?/g, '')
}
