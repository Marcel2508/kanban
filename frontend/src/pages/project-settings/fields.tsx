// Small inline editors shared by the project settings tabs (lanes, versions, labels, types).

import { LABEL_COLORS, type LabelColor } from '../../api'
import { LabelDot } from '../../components/issue/Labels'
import { Picker } from '../../components/Picker'
import { IconChevronDown } from '../../components/ui'
import { useT, type TKey } from '../../i18n'

export { NameInput } from '../../components/NameInput'

/** Colour of a label or issue type; `auto` shows "server picks one" (new labels). */
export function ColorPicker({ value, onChange, disabled, auto }: { value: LabelColor; onChange: (c: LabelColor) => void; disabled?: boolean; auto?: boolean }) {
  const t = useT()
  return (
    <Picker
      className="as-input-sm color-picker"
      ariaLabel={t('label.color')}
      width={180}
      disabled={disabled}
      value={auto ? '' : value}
      options={LABEL_COLORS.map((c) => ({ value: c, label: t(`label.c.${c}` as TKey), icon: <LabelDot color={c} /> }))}
      onChange={(c) => onChange(c as LabelColor)}
    >
      {auto ? <span className="label-dot auto" aria-hidden /> : <LabelDot color={value} />}
      <span className="caret"><IconChevronDown /></span>
    </Picker>
  )
}
