// One Server-Sent Events connection per browser tab (/api/events) shared by everything that wants
// live updates: the personal events (notifications) and the events of the project on screen.
//
// Why one: browsers allow only 6 HTTP/1.1 connections per host across all tabs. With a stream per
// purpose and tab, three tabs on plain http (or behind a proxy without HTTP/2) used them all and
// every further request (opening an issue) waited forever. Hidden tabs close their stream too and
// reconnect when shown again; listeners get onOpen then to catch up on what they missed.

export interface StreamEvent {
  type?: string
  issue_key?: string
  [k: string]: unknown
}

export interface StreamListener {
  /** project key whose events this listener wants (personal events always come) */
  project?: string
  onEvent: (e: StreamEvent) => void
  /** the stream (re)connected: refetch what may have changed meanwhile */
  onOpen?: () => void
}

const listeners = new Set<StreamListener>()
let source: EventSource | null = null
let sourceUrl = ''
let sourceProject: string | undefined
let scheduled = false

function wanted(): { url: string; project?: string } | null {
  if (listeners.size === 0 || document.visibilityState === 'hidden') return null
  const project = [...listeners].map((l) => l.project).find(Boolean)
  return { url: '/api/events' + (project ? `?project=${encodeURIComponent(project)}` : ''), project }
}

function sync() {
  scheduled = false
  const next = wanted()
  if (next && source && next.url === sourceUrl && source.readyState !== EventSource.CLOSED) return
  source?.close()
  source = null
  sourceUrl = ''
  if (!next) return
  const es = new EventSource(next.url)
  source = es
  sourceUrl = next.url
  sourceProject = next.project
  // EventSource reconnects by itself; on every (re)open listeners catch up.
  es.onopen = () => listeners.forEach((l) => l.onOpen?.())
  es.onmessage = (msg) => {
    let e: StreamEvent
    try {
      e = JSON.parse(msg.data as string) as StreamEvent
    } catch {
      return // ignore malformed events
    }
    listeners.forEach((l) => {
      if (!l.project || l.project === sourceProject) l.onEvent(e)
    })
  }
}

/** Re-evaluates the connection once per task (a page switch unmounts and mounts listeners together). */
function schedule() {
  if (scheduled) return
  scheduled = true
  queueMicrotask(sync)
}

if (typeof document !== 'undefined') document.addEventListener('visibilitychange', schedule)

/** Adds a listener; returns the function that removes it. */
export function subscribeEvents(l: StreamListener): () => void {
  listeners.add(l)
  schedule()
  return () => {
    listeners.delete(l)
    schedule()
  }
}
