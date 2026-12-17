// Keeping open tabs in step with deploys. Asset files carry a content hash, so a tab opened before a
// deploy keeps running its old build: the server names the build it ships on every API response
// (X-Kanban-Build, its entry script), and when that differs from the running one the app offers a
// reload. A chunk of the old build that is gone after the deploy reloads the page once the server
// confirms a newer build (else components/LoadError.tsx shows a reload button).

/** Dispatched on window (once per page load) when the server ships another build than the one running. */
export const NEW_BUILD_EVENT = 'kanban:new-build'

/** The entry script of the running build ("index-sYMVogcH.js"); null in the dev server or tests. */
export function runningBuild(doc: Document = document): string | null {
  const src = doc.querySelector<HTMLScriptElement>('script[type="module"][src^="/assets/"]')?.getAttribute('src')
  return src ? src.slice('/assets/'.length) : null
}

let announced = false

/** Compares the server's build (header of an API response) with the running one; announces a difference once. */
export function noteServerBuild(server: string | null, running: string | null = runningBuild()) {
  if (announced || !server || !running || server === running) return
  announced = true
  window.dispatchEvent(new Event(NEW_BUILD_EVENT))
}

/** For tests. */
export function resetBuildNotice() {
  announced = false
}

const RELOADED_AT = 'kanban:chunk-reload'

/** The response header naming the build the server ships (see backend/internal/app/spa.go). */
export const BUILD_HEADER = 'X-Kanban-Build'

/** Asks the server which build it ships; null when it can't be reached or names none. */
export async function serverBuild(): Promise<string | null> {
  try {
    const res = await fetch('/', { method: 'HEAD', cache: 'no-store', credentials: 'same-origin' })
    return res.headers.get(BUILD_HEADER)
  } catch {
    return null
  }
}

/**
 * A lazily loaded part of the app (a page, the issue panel …) failed to load. After a deploy its file no
 * longer exists: then load the new build. Only when the server really ships another build (offline or a
 * restarting server: the error stays, nothing reloads), and at most once per 30 s against loops.
 */
export async function onChunkLoadError({ storage = sessionStorage, reload = () => window.location.reload(), now = Date.now(), check = serverBuild, running = runningBuild() }: {
  storage?: Storage
  reload?: () => void
  now?: number
  check?: () => Promise<string | null>
  running?: string | null
} = {}) {
  const last = Number(storage.getItem(RELOADED_AT) ?? 0)
  if (now - last < 30_000 || !running) return
  const server = await check()
  if (!server || server === running) return
  storage.setItem(RELOADED_AT, String(now))
  reload()
}
