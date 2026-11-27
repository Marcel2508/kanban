import { lazy, Suspense, type ComponentProps } from 'react'

// The dialog includes the Markdown editor; load it on first use.
const CreateIssueModal = lazy(() => import('./CreateIssueModal'))

/** Lazy wrapper around CreateIssueModal (renders nothing while the chunk loads). */
export function LazyCreateIssueModal(props: ComponentProps<typeof CreateIssueModal>) {
  return (
    <Suspense fallback={null}>
      <CreateIssueModal {...props} />
    </Suspense>
  )
}
