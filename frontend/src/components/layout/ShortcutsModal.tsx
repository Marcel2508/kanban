import type { ReactNode } from 'react'
import { useT } from '../../i18n'
import { modKeyLabel } from '../../lib/keyboard'
import { Modal } from '../ui'
import { SourceLink } from './SourceLink'

export function ShortcutsModal({ onClose }: { onClose: () => void }) {
  const t = useT()
  const then = <span className="then">{t('sc.then')}</span>
  const rows: [string, ReactNode][] = [
    [t('sc.new'), <kbd>C</kbd>],
    [t('sc.search'), <><kbd>{modKeyLabel}</kbd><kbd>K</kbd></>],
    [t('sc.filter'), <kbd>/</kbd>],
    [t('sc.goBoard'), <><kbd>G</kbd>{then}<kbd>B</kbd></>],
    [t('sc.goBacklog'), <><kbd>G</kbd>{then}<kbd>L</kbd></>],
    [t('roadmap.scGo'), <><kbd>G</kbd>{then}<kbd>R</kbd></>],
    [t('roadmap.scEdit'), <kbd>E</kbd>],
    [t('sc.goSettings'), <><kbd>G</kbd>{then}<kbd>S</kbd></>],
    [t('sc.full'), <kbd>F</kbd>],
    [t('sc.menu'), <kbd>{t('sc.rightClick')}</kbd>],
    [t('sc.send'), <><kbd>{modKeyLabel}</kbd><kbd>↵</kbd></>],
    [t('sc.close'), <kbd>Esc</kbd>],
    [t('sc.help'), <kbd>?</kbd>],
  ]
  return (
    <Modal title={t('sc.title')} onClose={onClose} width={460}>
      <table className="shortcuts">
        <tbody>
          {rows.map(([label, keys]) => <tr key={label}><td>{label}</td><td>{keys}</td></tr>)}
        </tbody>
      </table>
      <SourceLink className="source-link-dialog" />
    </Modal>
  )
}
