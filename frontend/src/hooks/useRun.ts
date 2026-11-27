import { useCallback, useState } from 'react'
import { errorText, useT } from '../i18n'
import { toast } from '../components/ui/toast'

/** Outcome of an action run through useRun(). */
export type Attempt<R> = { ok: true; value: R } | { ok: false }

/**
 * Runs an async action and reports failures as an error toast (and successes, if a
 * message is given). Never throws; check `ok` before using `value`.
 */
export function useRun() {
  const t = useT()
  return useCallback(
    async <R,>(fn: () => Promise<R>, success?: string): Promise<Attempt<R>> => {
      try {
        const value = await fn()
        if (success) toast(success)
        return { ok: true, value }
      } catch (e) {
        toast(errorText(t, e), 'err')
        return { ok: false }
      }
    },
    [t],
  )
}

/**
 * Form submission state: `busy` while running, `error` holds the translated message of the
 * last failure (shown inline instead of as a toast). Resolves true on success.
 */
export function useSubmit() {
  const t = useT()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const submit = useCallback(
    async (fn: () => Promise<unknown>): Promise<boolean> => {
      setBusy(true)
      setError(null)
      try {
        await fn()
        return true
      } catch (e) {
        setError(errorText(t, e))
        return false
      } finally {
        setBusy(false)
      }
    },
    [t],
  )
  return { busy, error, setError, submit }
}
