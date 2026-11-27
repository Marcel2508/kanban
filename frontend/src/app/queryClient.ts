import { MutationCache, QueryCache, QueryClient } from '@tanstack/react-query'
import { ApiError, qk, UNAUTHORIZED_EVENT } from '../api'

const statusOf = (err: unknown) => (err instanceof ApiError ? err.status : undefined)

/**
 * The app's query client. Any 401 means the session expired or was revoked: the user is
 * dropped from the cache so the auth gate shows the login screen. Client errors (4xx) are
 * not retried.
 */
export function createQueryClient(): QueryClient {
  const onError = (err: unknown) => {
    if (statusOf(err) === 401) client.setQueryData(qk.me, null)
  }
  const client: QueryClient = new QueryClient({
    queryCache: new QueryCache({ onError }),
    mutationCache: new MutationCache({ onError }),
    defaultOptions: {
      queries: {
        retry: (count, err) => {
          const status = statusOf(err)
          if (status && status >= 400 && status < 500) return false
          return count < 2
        },
        refetchOnWindowFocus: true,
        staleTime: 10_000,
      },
    },
  })
  window.addEventListener(UNAUTHORIZED_EVENT, () => client.setQueryData(qk.me, null))
  return client
}
