import { Component, type ReactNode } from 'react'
import { useT } from '../i18n'

interface Props {
  children: ReactNode
  /** a change (e.g. the page's path) tries again after a failure */
  resetKey?: string
  /** puts the message in place, e.g. inside the panel's frame */
  wrap?: (message: ReactNode) => ReactNode
}

/**
 * Catches what would otherwise unmount the whole app: above all a part of the app (page, issue panel,
 * dialog) whose file failed to load, e.g. while the server restarts for an update. Shows a message with
 * a reload button instead of a white page.
 */
export class LoadErrorBoundary extends Component<Props, { failed: boolean }> {
  state = { failed: false }
  static getDerivedStateFromError() {
    return { failed: true }
  }
  componentDidCatch(error: unknown) {
    console.error(error)
  }
  componentDidUpdate(prev: Props) {
    if (this.state.failed && prev.resetKey !== this.props.resetKey) this.setState({ failed: false })
  }
  render() {
    if (!this.state.failed) return this.props.children
    return this.props.wrap ? this.props.wrap(<LoadFailed />) : <LoadFailed />
  }
}

function LoadFailed() {
  const t = useT()
  return (
    <div className="center-screen load-failed" role="alert">
      <p>{t('app.loadFailed')}</p>
      <button type="button" className="btn btn-primary" onClick={() => window.location.reload()}>{t('app.reload')}</button>
    </div>
  )
}
