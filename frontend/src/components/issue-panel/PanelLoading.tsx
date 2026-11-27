import { IconX, PanelSkeleton, Skeleton } from '../ui'

/** Panel loading state; also the Suspense fallback while the lazy panel chunk loads (keep this file small). */
export function PanelLoading({ onClose }: { onClose: () => void }) {
  return (
    <div className="panel-inner">
      <div className="panel-top"><Skeleton w={120} h={12} /><button className="icon-btn" onClick={onClose}><IconX /></button></div>
      <PanelSkeleton />
    </div>
  )
}
