import { IconMonitor, IconMoon, IconSun } from '../../components/ui'
import { useT } from '../../i18n'
import { COLOR_MODES, useColorMode, type ColorMode } from './mode'
import './theme.css'

const ICONS: Record<ColorMode, () => React.JSX.Element> = { system: IconMonitor, light: IconSun, dark: IconMoon }

/** Segmented control: match system / light / dark (stored per device). `labels` shows the names next to the icons. */
export function ColorModeSwitch({ labels = false }: { labels?: boolean }) {
  const t = useT()
  const [mode, setMode] = useColorMode()
  return (
    <div className={`mode-switch ${labels ? 'with-labels' : ''}`} role="radiogroup" aria-label={t('mode.label')}>
      {COLOR_MODES.map((m) => {
        const Icon = ICONS[m]
        return (
          <button
            key={m}
            type="button"
            role="radio"
            aria-checked={mode === m}
            className={mode === m ? 'on' : ''}
            onClick={() => setMode(m)}
            title={t(`mode.${m}`)}
            aria-label={t(`mode.${m}`)}
          >
            <Icon />{labels && <span>{t(`mode.${m}`)}</span>}
          </button>
        )
      })}
    </div>
  )
}
