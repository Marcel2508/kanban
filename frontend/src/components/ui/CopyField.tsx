import { useRef } from 'react'
import { copyText, selectContents } from '../../lib/clipboard'
import { useT } from '../../i18n'
import { IconCopy } from './icons'
import { toast } from './toast'

/**
 * Read-only value with a copy button (tokens, webhook URLs, setup snippets).
 * `label` shows text next to the icon; without it the button is icon-only.
 */
export function CopyField({ value, multiline, label }: { value: string; multiline?: boolean; label?: string }) {
  const t = useT()
  const ref = useRef<HTMLDivElement>(null)
  const copy = async () => {
    if (await copyText(value)) return toast(t('app.copied'))
    // Last resort: select the value so Ctrl/Cmd+C copies it.
    selectContents(ref.current?.firstElementChild ?? null)
    toast(t('app.copyManual'), 'err')
  }
  const title = label ?? t('app.copyLink')
  return (
    <div className="copy-field" ref={ref}>
      {multiline ? <pre>{value}</pre> : <code>{value}</code>}
      <button type="button" onClick={copy} aria-label={title} title={title}>
        <IconCopy />{label && <> <span className="copy-label">{label}</span></>}
      </button>
    </div>
  )
}
