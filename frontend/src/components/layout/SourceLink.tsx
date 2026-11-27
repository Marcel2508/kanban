import { APP_VERSION, SOURCE_URL } from '../../app/meta'
import { useT } from '../../i18n'

/** Subtle "Source code (AGPL-3.0) · v1.2.3" link (AGPL §13 network-use notice). */
export function SourceLink({ className = '' }: { className?: string }) {
  const t = useT()
  return (
    <span className={`source-link ${className}`}>
      <a href={SOURCE_URL} target="_blank" rel="noopener noreferrer">{t('app.sourceCode')}</a>
      <span aria-hidden> · </span>
      <span title={t('app.version')}>v{APP_VERSION}</span>
    </span>
  )
}
