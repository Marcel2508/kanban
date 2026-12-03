import { useState, type ReactNode } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { qk, sendTestEmail } from '../../api'
import { useMeData, useRun } from '../../hooks'
import { errorText, useT } from '../../i18n'
import { Select } from '../../components/Picker'
import { SaveBar, SecretInput, SettingsRow, SettingsSection, useSettingsForm } from '../../components/Settings'
import { CopyField, ListSkeleton, Switch, toast } from '../../components/ui'
import {
  loadSettings, probeSso, saveSettings, settingsKey,
  type EmailSettings, type GeneralSettings, type Section, type SecuritySettings, type Source, type SsoProbe, type SsoSettings,
} from './api'
import './settings.css'

// ---------- shared bits ----------

function SourceBadge({ source }: { source: Source }) {
  const t = useT()
  // Only flag values that still come from a legacy environment variable.
  if (source !== 'env') return null
  return <span className="cfg-source cfg-source-env">{t('cfg.fromEnv')}</span>
}

function Label({ children, source }: { children: ReactNode; source?: Source }) {
  return <>{children}{source && <SourceBadge source={source} />}</>
}

/** Load + save one settings section with the shared toast/error handling. */
function useSection<T>(section: Section) {
  const t = useT()
  const qc = useQueryClient()
  const q = useQuery({ queryKey: settingsKey(section), queryFn: () => loadSettings<T>(section) })
  const [saving, setSaving] = useState(false)
  const save = async (body: unknown): Promise<boolean> => {
    setSaving(true)
    try {
      const next = await saveSettings<T>(section, body)
      qc.setQueryData(settingsKey(section), next)
      if (section === 'general') qc.invalidateQueries({ queryKey: qk.me })
      if (section === 'sso') qc.invalidateQueries({ queryKey: qk.oidcConfig })
      toast(t('cfg.saved'))
      return true
    } catch (e) {
      toast(errorText(t, e), 'err')
      return false
    } finally {
      setSaving(false)
    }
  }
  return { data: q.data, saving, save }
}

// ---------- General ----------

/** Whether two origins name the same address (case and a trailing slash aside). */
const sameAddress = (a: string, b: string) => a.trim().replace(/\/+$/, '').toLowerCase() === b.trim().replace(/\/+$/, '').toLowerCase()

export function GeneralSettingsView() {
  const t = useT()
  const { data, saving, save } = useSection<GeneralSettings>('general')
  const form = useSettingsForm({
    app_url: data?.app_url ?? '',
    extra_urls: (data?.extra_urls ?? []).join('\n'),
    max_upload_mb: String(data?.max_upload_mb ?? ''),
  })
  if (!data) return <ListSkeleton />
  const origin = window.location.origin
  const d = form.draft
  const extras = d.extra_urls.split('\n').map((l) => l.trim()).filter(Boolean)
  const known = [d.app_url, ...extras].some((u) => sameAddress(u, origin))
  return (
    <>
      <SettingsSection title={t('cfg.general.title')} description={t('cfg.general.desc')}>
        <SettingsRow label={<Label source={data.app_url_source}>{t('cfg.general.appUrl')}</Label>} hint={t('cfg.general.appUrlHint')} htmlFor="cfg-app-url" align="start">
          <input id="cfg-app-url" className="input mono" type="url" inputMode="url" value={d.app_url} onChange={(e) => form.set('app_url', e.target.value)} placeholder="https://kanban.example.com" />
          {!known && (
            <div className="cfg-inline-note">
              <span>{t('cfg.general.mismatch', { origin })}</span>
              <span className="cfg-inline-actions">
                <button type="button" className="btn btn-sm" onClick={() => form.set('app_url', origin)}>{t('cfg.general.useCurrent')}</button>
                <button type="button" className="btn btn-sm" onClick={() => form.set('extra_urls', [...extras, origin].join('\n'))}>{t('cfg.general.addCurrent')}</button>
              </span>
            </div>
          )}
        </SettingsRow>
        <SettingsRow label={t('cfg.general.extraUrls')} hint={t('cfg.general.extraUrlsHint')} htmlFor="cfg-extra-urls" align="start">
          <textarea id="cfg-extra-urls" className="input mono" rows={Math.min(Math.max(extras.length + 1, 2), 8)} value={d.extra_urls}
            onChange={(e) => form.set('extra_urls', e.target.value)} placeholder="https://support.example.com" spellCheck={false} />
        </SettingsRow>
        <SettingsRow label={<Label source={data.max_upload_source}>{t('cfg.general.maxUpload')}</Label>} hint={t('cfg.general.maxUploadHint', { max: data.max_upload_limit })} htmlFor="cfg-upload">
          <div className="input-suffix">
            <input id="cfg-upload" className="input" type="number" min={1} max={data.max_upload_limit} value={d.max_upload_mb} onChange={(e) => form.set('max_upload_mb', e.target.value)} />
            <span>MB</span>
          </div>
        </SettingsRow>
      </SettingsSection>
      <SaveBar dirty={form.dirty} saving={saving} onDiscard={form.reset}
        // the server normalizes the list: reset the draft to what it saved, even when that didn't change
        onSave={async () => { if (await save({ app_url: d.app_url, extra_urls: extras, max_upload_mb: Number(d.max_upload_mb) || 0 })) form.reset() }} />
    </>
  )
}

// ---------- Email ----------

const DIGEST_CHOICES = [0, 5, 15, 30, 60]

/** Bundling windows offered, keeping a value set elsewhere (API) selectable. */
function digestChoices(current: number): number[] {
  return DIGEST_CHOICES.includes(current) ? DIGEST_CHOICES : [...DIGEST_CHOICES, current].sort((a, b) => a - b)
}

export function EmailSettingsView() {
  const t = useT()
  const me = useMeData()
  const { data, saving, save } = useSection<EmailSettings>('email')
  const form = useSettingsForm({
    host: data?.host ?? '', port: String(data?.port ?? 587), security: data?.security ?? 'starttls', user: data?.user ?? '', from: data?.from ?? '',
    digest: String(data?.digest_minutes ?? 5),
  })
  const [password, setPassword] = useState('')
  const [removePw, setRemovePw] = useState(false)
  const [to, setTo] = useState(me.user.email)
  const [sending, setSending] = useState(false)
  const run = useRun()
  if (!data) return <ListSkeleton />
  const d = form.draft
  const dirty = form.dirty || password !== '' || removePw

  const doSave = async () => {
    const { digest, ...smtp } = d
    const ok = await save({ ...smtp, port: Number(d.port) || 0, digest_minutes: Number(digest), password, password_remove: removePw && !password })
    if (ok) { setPassword(''); setRemovePw(false) }
  }
  const sendTest = async () => {
    setSending(true)
    await run(() => sendTestEmail(to), t('admin.testEmailSent'))
    setSending(false)
  }

  return (
    <>
      <SettingsSection title={t('cfg.email.title')} description={t('cfg.email.desc')}>
        <div className={`note ${data.configured ? 'note-ok' : ''}`}>{data.configured ? t('cfg.email.configured') : t('cfg.email.notConfigured')}</div>
        {data.source === 'env' && <div className="note note-info">{t('cfg.envNote')}</div>}
        <SettingsRow label={t('cfg.email.host')} hint={t('cfg.email.hostHint')} htmlFor="cfg-smtp-host">
          <input id="cfg-smtp-host" className="input" autoCapitalize="none" autoCorrect="off" spellCheck={false} value={d.host} onChange={(e) => form.set('host', e.target.value)} placeholder="smtp.example.com" autoComplete="off" />
        </SettingsRow>
        <SettingsRow label={t('cfg.email.port')} hint={t('cfg.email.portHint')} htmlFor="cfg-smtp-port">
          <input id="cfg-smtp-port" className="input input-narrow" type="number" min={1} max={65535} value={d.port} onChange={(e) => form.set('port', e.target.value)} />
        </SettingsRow>
        <SettingsRow label={t('cfg.email.security')}>
          <Select
            ariaLabel={t('cfg.email.security')}
            value={d.security}
            onChange={(v) => form.set('security', v as EmailSettings['security'])}
            options={(['starttls', 'tls', 'none'] as const).map((s) => ({ value: s, label: t(`cfg.email.sec.${s}`) }))}
          />
        </SettingsRow>
        <SettingsRow label={t('cfg.email.user')} hint={t('cfg.email.userHint')} htmlFor="cfg-smtp-user">
          <input id="cfg-smtp-user" className="input" autoCapitalize="none" autoCorrect="off" spellCheck={false} value={d.user} onChange={(e) => form.set('user', e.target.value)} autoComplete="off" />
        </SettingsRow>
        <SettingsRow label={t('cfg.email.password')} hint={t('cfg.email.passwordHint')} htmlFor="cfg-smtp-pass">
          <SecretInput
            id="cfg-smtp-pass"
            isSet={data.password_set && !removePw}
            value={password}
            onChange={(v) => { setPassword(v); if (v) setRemovePw(false) }}
            onClear={() => { setPassword(''); setRemovePw(true) }}
          />
        </SettingsRow>
        <SettingsRow label={t('cfg.email.from')} hint={t('cfg.email.fromHint')} htmlFor="cfg-smtp-from">
          <input id="cfg-smtp-from" className="input" value={d.from} onChange={(e) => form.set('from', e.target.value)} placeholder="Kanban <kanban@example.com>" />
        </SettingsRow>
        <SettingsRow label={t('cfg.email.digest')} hint={t('cfg.email.digestHint')}>
          <Select
            ariaLabel={t('cfg.email.digest')}
            value={d.digest}
            onChange={(v) => form.set('digest', v)}
            options={digestChoices(Number(d.digest)).map((m) => ({
              value: String(m),
              label: m === 0 ? t('cfg.email.digestOff') : t('cfg.email.digestN', { n: m }),
            }))}
          />
        </SettingsRow>
        <SettingsRow label={t('cfg.email.test')} hint={dirty ? t('cfg.saveFirst') : t('cfg.email.testHint')}>
          <form className="inline-form inline-form-flush" onSubmit={(e) => { e.preventDefault(); sendTest() }}>
            <input className="input" type="email" value={to} autoCapitalize="none" autoCorrect="off" spellCheck={false} onChange={(e) => setTo(e.target.value)} aria-label={t('admin.recipient')} />
            <button className="btn" disabled={sending || dirty || !data.configured}>{t('admin.send')}</button>
          </form>
        </SettingsRow>
      </SettingsSection>
      <SaveBar dirty={dirty} saving={saving} onSave={doSave} onDiscard={() => { form.reset(); setPassword(''); setRemovePw(false) }} />
    </>
  )
}

// ---------- Sign-in & SSO ----------

export function SsoSettingsView() {
  const t = useT()
  const { data, saving, save } = useSection<SsoSettings>('sso')
  const form = useSettingsForm({
    enabled: data?.enabled ?? false,
    issuer: data?.issuer ?? '',
    client_id: data?.client_id ?? '',
    display_name: data?.display_name ?? '',
    scopes: data?.scopes ?? 'openid email profile',
    auto_create: data?.auto_create ?? true,
    link_by_email: data?.link_by_email ?? true,
    trust_email: data?.trust_email ?? false,
    allowed_domains: data?.allowed_domains ?? '',
    admin_group: data?.admin_group ?? '',
    groups_claim: data?.groups_claim ?? 'groups',
    password_login: data?.password_login ?? true,
  })
  const [secret, setSecret] = useState('')
  const [removeSecret, setRemoveSecret] = useState(false)
  const [probe, setProbe] = useState<SsoProbe | null>(null)
  const [probing, setProbing] = useState(false)
  if (!data) return <ListSkeleton />
  const d = form.draft
  const dirty = form.dirty || secret !== '' || removeSecret

  const doSave = async () => {
    const ok = await save({ ...d, client_secret: secret, client_secret_remove: removeSecret && !secret })
    if (ok) { setSecret(''); setRemoveSecret(false) }
  }
  const runProbe = async () => {
    setProbing(true)
    setProbe(null)
    try {
      setProbe(await probeSso(d.issuer))
    } catch (e) {
      setProbe({ ok: false, issuer: d.issuer, error: errorText(t, e) })
    } finally {
      setProbing(false)
    }
  }
  // Technical values (URLs, IDs, claims, domains): no auto-capitalisation/-correction on phones.
  const text = (key: keyof typeof d, id: string, placeholder?: string, mono = false) => (
    <input id={id} className={`input ${mono ? 'mono' : ''}`} {...(key === 'display_name' ? {} : { autoCapitalize: 'none', autoCorrect: 'off', spellCheck: false })} value={String(d[key])} placeholder={placeholder} autoComplete="off"
      onChange={(e) => form.set(key, e.target.value as never)} />
  )
  const toggle = (key: 'enabled' | 'auto_create' | 'link_by_email' | 'trust_email' | 'password_login', label: string) => (
    <Switch checked={d[key]} label={label} onChange={(v) => form.set(key, v)} />
  )

  return (
    <>
      <SettingsSection title={t('cfg.sso.title')} description={t('cfg.sso.desc')}>
        <div className={`note ${data.active ? 'note-ok' : 'note-neutral'}`}>
          {data.active ? t('cfg.sso.active', { name: data.display_name }) : t('cfg.sso.inactive')}
        </div>
        {data.source === 'env' && <div className="note note-info">{t('cfg.envNote')}</div>}
        <SettingsRow label={t('cfg.sso.enabled')} hint={t('cfg.sso.enabledHint')}>{toggle('enabled', t('cfg.sso.enabled'))}</SettingsRow>
        <SettingsRow label={t('cfg.sso.issuer')} hint={t('cfg.sso.issuerHint')} htmlFor="cfg-sso-issuer" align="start">
          <div className="cfg-with-action">
            {text('issuer', 'cfg-sso-issuer', 'https://sso.example.com/realms/team', true)}
            <button type="button" className="btn" disabled={probing || !d.issuer.trim()} onClick={runProbe}>
              {probing ? t('cfg.sso.testing') : t('cfg.sso.test')}
            </button>
          </div>
          {probe && (
            <div className={`cfg-probe ${probe.ok ? 'ok' : 'fail'}`} role="status">
              <strong>{probe.ok ? t('cfg.sso.probeOk') : t('cfg.sso.probeFail', { error: probe.error ?? '' })}</strong>
              {probe.ok && (
                <dl>
                  <dt>authorize</dt><dd className="mono">{probe.authorization_endpoint}</dd>
                  <dt>token</dt><dd className="mono">{probe.token_endpoint}</dd>
                  {probe.userinfo_endpoint && <><dt>userinfo</dt><dd className="mono">{probe.userinfo_endpoint}</dd></>}
                </dl>
              )}
              {probe.ok && probe.pkce_s256 === false && <p className="muted small">{t('cfg.sso.probeNoPkce')}</p>}
            </div>
          )}
        </SettingsRow>
        <SettingsRow label={t('cfg.sso.clientId')} htmlFor="cfg-sso-client">{text('client_id', 'cfg-sso-client', 'kanban', true)}</SettingsRow>
        <SettingsRow label={t('cfg.sso.clientSecret')} hint={t('cfg.sso.clientSecretHint')} htmlFor="cfg-sso-secret">
          <SecretInput
            id="cfg-sso-secret"
            isSet={data.client_secret_set && !removeSecret}
            value={secret}
            onChange={(v) => { setSecret(v); if (v) setRemoveSecret(false) }}
            onClear={() => { setSecret(''); setRemoveSecret(true) }}
          />
        </SettingsRow>
        <SettingsRow label={t('cfg.sso.redirect')} hint={t(data.redirect_uris.length > 1 ? 'cfg.sso.redirectsHint' : 'cfg.sso.redirectHint')} align="start">
          <div className="stack-sm">
            {data.redirect_uris.map((u) => <CopyField key={u} value={u} />)}
          </div>
        </SettingsRow>
        <SettingsRow label={t('cfg.sso.displayName')} hint={t('cfg.sso.displayNameHint')} htmlFor="cfg-sso-name">{text('display_name', 'cfg-sso-name', 'Keycloak')}</SettingsRow>
        <SettingsRow label={t('cfg.sso.scopes')} hint={t('cfg.sso.scopesHint')} htmlFor="cfg-sso-scopes">{text('scopes', 'cfg-sso-scopes', 'openid email profile', true)}</SettingsRow>
      </SettingsSection>

      <SettingsSection title={t('cfg.sso.accounts')} description={t('cfg.sso.accountsDesc')}>
        <SettingsRow label={t('cfg.sso.autoCreate')} hint={t('cfg.sso.autoCreateHint')}>{toggle('auto_create', t('cfg.sso.autoCreate'))}</SettingsRow>
        <SettingsRow label={t('cfg.sso.linkByEmail')} hint={t('cfg.sso.linkByEmailHint')}>{toggle('link_by_email', t('cfg.sso.linkByEmail'))}</SettingsRow>
        <SettingsRow label={t('cfg.sso.trustEmail')} hint={t('cfg.sso.trustEmailHint')}>{toggle('trust_email', t('cfg.sso.trustEmail'))}</SettingsRow>
        <SettingsRow label={t('cfg.sso.domains')} hint={t('cfg.sso.domainsHint')} htmlFor="cfg-sso-domains">{text('allowed_domains', 'cfg-sso-domains', 'example.com')}</SettingsRow>
        <SettingsRow label={t('cfg.sso.adminGroup')} hint={t('cfg.sso.adminGroupHint')} htmlFor="cfg-sso-admin">{text('admin_group', 'cfg-sso-admin', 'kanban-admins')}</SettingsRow>
        <SettingsRow label={t('cfg.sso.groupsClaim')} hint={t('cfg.sso.groupsClaimHint')} htmlFor="cfg-sso-claim">{text('groups_claim', 'cfg-sso-claim', 'groups', true)}</SettingsRow>
        <SettingsRow label={t('cfg.sso.passwordLogin')} hint={t('cfg.sso.passwordLoginHint')}>{toggle('password_login', t('cfg.sso.passwordLogin'))}</SettingsRow>
      </SettingsSection>
      <SaveBar dirty={dirty} saving={saving} onSave={doSave} onDiscard={() => { form.reset(); setSecret(''); setRemoveSecret(false) }} />
    </>
  )
}

// ---------- Security ----------

export function SecuritySettingsView() {
  const t = useT()
  const { data, saving, save } = useSection<SecuritySettings>('security')
  const form = useSettingsForm({ trust_proxy: data?.trust_proxy ?? false })
  if (!data) return <ListSkeleton />
  const d = form.draft
  const yesNo = (v: boolean) => <span className={`cfg-state ${v ? 'on' : ''}`}>{v ? t('cfg.on') : t('cfg.off')}</span>
  return (
    <>
      <SettingsSection title={t('cfg.sec.title')} description={t('cfg.sec.desc')}>
        <SettingsRow label={<Label source={data.trust_proxy_source}>{t('cfg.sec.trustProxy')}</Label>} hint={t('cfg.sec.trustProxyHint')} align="start">
          <Switch checked={d.trust_proxy} label={t('cfg.sec.trustProxy')} onChange={(v) => form.set('trust_proxy', v)} />
          {d.trust_proxy && !data.forwarded_header_seen && <div className="note cfg-row-note">{t('cfg.sec.warnNoHeader')}</div>}
          {!d.trust_proxy && data.forwarded_header_seen && <div className="note note-info cfg-row-note">{t('cfg.sec.infoHeader')}</div>}
        </SettingsRow>
        <SettingsRow label={t('cfg.sec.clientIp')}><span className="mono">{data.client_ip}</span></SettingsRow>
        <SettingsRow label={t('cfg.sec.cookieSecure')} hint={t('cfg.sec.cookieSecureHint')}>{yesNo(data.cookie_secure)}</SettingsRow>
        <SettingsRow label={t('cfg.sec.hsts')} hint={t('cfg.sec.hstsHint')}>{yesNo(data.hsts)}</SettingsRow>
        <SettingsRow label={t('cfg.sec.setupToken')} hint={t('cfg.sec.setupTokenHint')}><span className="mono muted">SETUP_TOKEN</span></SettingsRow>
        <SettingsRow label={t('cfg.sec.backup')} hint={t('cfg.sec.backupHint')}><span className="mono muted">DATA_DIR/secret.key</span></SettingsRow>
      </SettingsSection>
      <SaveBar dirty={form.dirty} saving={saving} onDiscard={form.reset} onSave={() => save({ trust_proxy: d.trust_proxy })} />
    </>
  )
}
