import { useQueryClient } from '@tanstack/react-query'
import { updateMyLang, type Lang, type Me } from '../../api'
import { qk } from '../../api/queryKeys'
import { errorText, setDeviceLang, useLang, useT } from '../../i18n'
import { toast } from '../ui'

const LANGS: { value: Lang; label: string; name: string }[] = [
  { value: 'de', label: 'DE', name: 'Deutsch' },
  { value: 'en', label: 'EN', name: 'English' },
]

/**
 * DE/EN switch. Signed in it changes the profile language (also used for e-mails); signed out
 * (login, setup) it is remembered on this device.
 */
export function LangSwitch({ signedIn }: { signedIn: boolean }) {
  const t = useT()
  const lang = useLang()
  const qc = useQueryClient()
  const pick = async (l: Lang) => {
    if (l === lang) return
    setDeviceLang(l)
    if (!signedIn) return
    const prev = qc.getQueryData<Me>(qk.me)
    if (prev) qc.setQueryData<Me>(qk.me, { ...prev, user: { ...prev.user, lang: l } })
    try {
      await updateMyLang(l)
    } catch (e) {
      if (prev) qc.setQueryData(qk.me, prev)
      toast(errorText(t, e), 'err')
    }
    qc.invalidateQueries({ queryKey: qk.me })
  }
  return (
    <div className="lang-switch" role="radiogroup" aria-label={t('user.lang')}>
      {LANGS.map((o) => (
        <button key={o.value} type="button" role="radio" aria-checked={lang === o.value} className={lang === o.value ? 'on' : ''} title={o.name} lang={o.value} onClick={() => pick(o.value)}>
          {o.label}
        </button>
      ))}
    </div>
  )
}
