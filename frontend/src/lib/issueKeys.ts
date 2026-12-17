// Issue keys in free text ("see WEB-42"): found only for projects the reader can see, so "UTF-8" or
// "ISO-9001" stay plain text. Used by the Markdown renderer and the issue title.

/** KEY-123: a project key (2–10 A–Z/0–9, starting with a letter), a dash and the issue number. */
const KEY = '([A-Z][A-Z0-9]{1,9})-(\\d{1,9})'

/**
 * A key not glued to a word: the character before it (captured, as Safari < 16.4 has no lookbehind)
 * is no letter, digit, "_", "-" or "@" (an @mention), and no letter, digit or "_" follows.
 */
const KEY_IN_TEXT = new RegExp(`(^|[^\\p{L}\\p{N}_@-])${KEY}(?![\\p{L}\\p{N}_])`, 'gu')
/** A whole issue key ("WEB-12"), nothing around it. */
export const ISSUE_KEY = new RegExp(`^${KEY.replace(/[()]/g, '')}$`)
/** /i/KEY and its Jira-style alias /browse/KEY. */
const KEY_PATH = new RegExp(`^/(?:i|browse)/(${KEY.replace(/[()]/g, '')})$`)

export type TextPart = string | { key: string }

/** The project key of an issue key ("WEB" of "WEB-42"). */
export function projectOfKey(issueKey: string): string {
  return issueKey.slice(0, issueKey.lastIndexOf('-'))
}

/** Splits text into plain parts and issue keys of `projects` (keys of other projects stay plain text). */
export function splitIssueKeys(text: string, projects: ReadonlySet<string>): TextPart[] {
  if (projects.size === 0) return [text]
  const out: TextPart[] = []
  let last = 0
  for (const m of text.matchAll(KEY_IN_TEXT)) {
    if (!projects.has(m[2]!)) continue
    const start = m.index + m[1]!.length
    if (start > last) out.push(text.slice(last, start))
    const key = `${m[2]}-${m[3]}`
    out.push({ key })
    last = start + key.length
  }
  if (last < text.length) out.push(text.slice(last))
  return out
}

/**
 * An issue key when `href` points at one of our issues (/i/KEY or /browse/KEY, also as absolute URL of this site,
 * and with ?full=1 as the panel's link button copies it).
 */
export function issueKeyOfHref(href: string | undefined, origin: string): string | null {
  if (!href || !(href.startsWith('/') || /^https?:\/\//i.test(href))) return null
  let u: URL
  try {
    u = new URL(href, origin)
  } catch {
    return null
  }
  if (u.origin !== origin || u.hash || (u.search && u.search !== '?full=1')) return null
  return KEY_PATH.exec(u.pathname)?.[1] ?? null
}

// Minimal mdast shape for the plugin below (avoids a dependency on @types/mdast).
type MdNode = { type: string; value?: string; url?: string; children?: MdNode[] }

/** Node types whose text must stay as it is (code, existing links). */
const SKIP = new Set(['link', 'linkReference', 'inlineCode', 'code', 'definition', 'html'])

/** remark plugin: issue keys of `projects` in text become links to /i/KEY. */
export function remarkIssueKeys(projects: ReadonlySet<string>) {
  return () => (tree: MdNode) => {
    if (projects.size === 0) return
    const walk = (n: MdNode) => {
      if (!n.children || SKIP.has(n.type)) return
      n.children = n.children.flatMap((c): MdNode[] => {
        if (c.type !== 'text') {
          walk(c)
          return [c]
        }
        const parts = splitIssueKeys(c.value ?? '', projects)
        if (parts.length === 1 && typeof parts[0] === 'string') return [c]
        return parts.map((p) =>
          typeof p === 'string' ? { type: 'text', value: p } : { type: 'link', url: `/i/${p.key}`, children: [{ type: 'text', value: p.key }] },
        )
      })
    }
    walk(tree)
  }
}
