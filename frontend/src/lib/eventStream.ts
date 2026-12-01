// One Server-Sent Events connection per browser tab (/api/events) shared by everything that wants
// live updates: the personal events (notifications) and the events of the project on screen.
//
// Why one: browsers allow only 6 HTTP/1.1 connections per host across all tabs. With a stream per
// purpose and tab, three tabs on plain http (or behind a proxy without HTTP/2) used them all and
// every further request (opening an issue) waited forever. Hidden tabs close their stream too and
// reconnect when shown again; listeners get onOpen then to catch up on what they missed.
//
// A tab shows one project at a time: if listeners name different projects, the first one's events
// are streamed. Personal events reach every listener.

export interface StreamEvent {
  type?: string
  issue_key?: string
}

export interface StreamListener {
  /** project key whose events this listener wants (personal events always come) */
  project?: string
  onEvent: (e: StreamEvent) => void
  /** the stream (re)connected: refetch what may have changed meanwhile */
  onOpen?: () => void
}

/** Event types of the personal stream; everything else belongs to the project. */
const PERSONAL = new Set(['notification'])
const RETRY_MIN = 3_000
const RETRY_MAX = 60_000

const listeners = new Set<StreamListener>()
let source: EventSource | null = null
let sourceUrl = ''
let scheduled = false
let retryDelay = RETRY_MIN
let retryTimer: ReturnType<typeof setTimeout> | undefined
// A project whose stream failed twice without ever opening (no access any more, deleted): the tab
// keeps the personal events without it until the project on screen changes or the tab is shown again.
let blockedProject: string | undefined
let failures = 0

function wanted(): { url: string; project?: string } | null {
  if (listeners.size === 0 || document.visibilityState === 'hidden') return null
  let project = [...listeners].map((l) => l.project).find(Boolean)
  if (project === blockedProject) project = undefined
  return { url: '/api/events' + (project ? `?project=${encodeURIComponent(project)}` : ''), project }
}

function each(fn: (l: StreamListener) => void) {
  listeners.forEach((l) => {
    try {
      fn(l)
    } catch (err) {
      console.error(err) // one failing listener must not starve the others
    }
  })
}

function sync() {
  scheduled = false
  const next = wanted()
  if (next && source && next.url === sourceUrl && source.readyState !== EventSource.CLOSED) return
  source?.close()
  source = null
  sourceUrl = ''
  if (!next) return
  const project = next.project
  const es = new EventSource(next.url)
  source = es
  sourceUrl = next.url
  let opened = false
  // EventSource reconnects by itself after network errors; on every (re)open listeners catch up.
  es.onopen = () => {
    opened = true
    failures = 0
    retryDelay = RETRY_MIN
    each((l) => l.onOpen?.())
  }
  // An HTTP error (401, 404, 429, a proxy's 502 while the server restarts) closes it for good: retry
  // with a growing delay, and after two failed attempts drop the project so notifications keep coming.
  es.onerror = () => {
    if (es !== source || es.readyState !== EventSource.CLOSED) return
    if (!opened && project && ++failures >= 2) {
      blockedProject = project
      failures = 0
    }
    clearTimeout(retryTimer)
    retryTimer = setTimeout(schedule, retryDelay)
    retryDelay = Math.min(retryDelay * 2, RETRY_MAX)
  }
  es.onmessage = (msg) => {
    let e: StreamEvent
    try {
      e = JSON.parse(msg.data as string) as StreamEvent
    } catch {
      return // ignore malformed events
    }
    const personal = PERSONAL.has(e.type ?? '')
    each((l) => {
      if (personal || !l.project || l.project === project) l.onEvent(e)
    })
  }
}

/** Re-evaluates the connection once per task (a page switch unmounts and mounts listeners together). */
function schedule() {
  if (scheduled) return
  scheduled = true
  queueMicrotask(sync)
}

if (typeof document !== 'undefined') {
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible') blockedProject = undefined // try the project again
    schedule()
  })
}

/** Adds a listener; returns the function that removes it. */
export function subscribeEvents(l: StreamListener): () => void {
  if (l.project && l.project !== blockedProject) blockedProject = undefined
  listeners.add(l)
  schedule()
  return () => {
    listeners.delete(l)
    if (blockedProject && ![...listeners].some((x) => x.project === blockedProject)) blockedProject = undefined
    schedule()
  }
}
