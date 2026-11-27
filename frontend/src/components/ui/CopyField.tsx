import { copyText } from '../../lib/clipboard'
import { useT } from '../../i18n'
import { IconCopy } from './icons'
import { toast } from './toast'

/**
 * Read-only value with a copy button (tokens, webhook URLs, setup snippets).
 * `label` shows text next to the icon; without it the button is icon-only.
 */
export function CopyField({ value, multiline, label }: { value: string; multiline?: boolean; label?: string }) {
  const t = useT()
  const copy = async () => {
    // Fallback: show the value in a toast so it can be copied manually.
    if (await copyText(value)) toast(t('app.copied'))
    else toast(value, 'err')
  }
  const title = label ?? t('app.copyLink')
  return (
    <div className="copy-field">
      {multiline ? <pre>{value}</pre> : <code>{value}</code>}
      <button type="button" onClick={copy} aria-label={title} title={title}>
        <IconCopy />{label && <> <span className="copy-label">{label}</span></>}
      </button>
    </div>
  )
}
