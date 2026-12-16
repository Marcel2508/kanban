import { APP_VERSION, SOURCE_URL, versionLabel } from '../../app/meta'
import { useT } from '../../i18n'

/**
 * Subtle "Source code (AGPL-3.0) · v1.2.3" link (AGPL §13 network-use notice).
 * `short` (narrow sidebar footer) drops the license from the label; it stays in the tooltip.
 */
export function SourceLink({ className = '', short = false }: { className?: string; short?: boolean }) {
  const t = useT()
  return (
    <span className={`source-link ${className}`}>
      <a href={SOURCE_URL} target="_blank" rel="noopener noreferrer" title={t('app.sourceCode')}>{t(short ? 'app.sourceCodeShort' : 'app.sourceCode')}</a>
      <span aria-hidden>{' · '}</span>
      <span title={t('app.version')}>{versionLabel(APP_VERSION)}</span>
    </span>
  )
}
