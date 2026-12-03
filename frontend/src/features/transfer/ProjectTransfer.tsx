import { useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import { Select } from '../../components/Picker'
import { ErrorNote, Field, Modal } from '../../components/ui'
import { toast } from '../../components/ui/toast'
import { useInvalidate, useProjects, useSubmit } from '../../hooks'
import { useT, type TKey } from '../../i18n'
import { exportUrl, importProject, type ImportCount, type ImportReport } from './api'
import './transfer.css'

/** Project settings (owners): download the project as one file. */
export function ExportSection({ projectKey }: { projectKey: string }) {
  const t = useT()
  return (
    <section className="card-section">
      <h2>{t('transfer.export')}</h2>
      <p className="section-desc">{t('transfer.exportDesc')}</p>
      <a className="btn" href={exportUrl(projectKey)} download>{t('transfer.download')}</a>
    </section>
  )
}

/** Report rows in the writer's order (importKinds in internal/importer/writer). */
const KINDS = ['lanes', 'users', 'sprints', 'versions', 'issues', 'epics', 'memberships', 'comments', 'attachments', 'links']

/**
 * Admin → Projects: import a project file. "Check" runs a dry run and shows its report; "Import" is
 * offered only for that report: inputs are locked while a request runs, and any change of file or
 * target drops the report (and the answer of a check still running).
 */
export function ImportProjectModal({ onClose }: { onClose: () => void }) {
  const t = useT()
  const projects = useProjects()
  const invalidate = useInvalidate()
  const navigate = useNavigate()
  const { busy, error, setError, submit } = useSubmit()
  const fileRef = useRef<HTMLInputElement>(null)
  const [file, setFile] = useState<File | null>(null)
  const [mode, setMode] = useState<'new' | 'into'>('new')
  const [key, setKey] = useState('')
  const [into, setInto] = useState('')
  const [report, setReport] = useState<ImportReport | null>(null)
  // the request a result belongs to: answers of older requests (or after closing) are dropped
  const seq = useRef(0)
  useEffect(() => () => { seq.current++ }, [])

  const changed = <V,>(set: (v: V) => void) => (v: V) => {
    set(v)
    seq.current++
    setReport(null)
    setError(null)
  }
  const target = mode === 'new' ? { key } : { into }
  const ready = !!file && (mode === 'new' || !!into)

  const go = async () => {
    if (!file || !ready || busy) return
    const dryRun = !report
    const mine = ++seq.current
    let r: ImportReport | undefined
    const ok = await submit(async () => { r = await importProject(file, target, dryRun) })
    if (mine !== seq.current) return
    if (!ok || !r) {
      setReport(null)
      return
    }
    if (dryRun) {
      setReport(r)
      return
    }
    await Promise.all([invalidate.projects(), invalidate.me()])
    toast(t(r.project_created ? 'transfer.created' : 'transfer.updated', { key: r.project_key }))
    onClose()
    navigate(`/p/${r.project_key}/board`)
  }

  return (
    <Modal title={t('transfer.import')} onClose={onClose} width={600}>
      <form className="stack transfer" onSubmit={(e) => { e.preventDefault(); void go() }}>
        <p className="muted small">{t('transfer.importDesc')}</p>
        <Field label={t('transfer.file')} hint={t('transfer.fileHint')}>
          <span className="transfer-file">
            <button type="button" className="btn btn-sm" disabled={busy} onClick={() => fileRef.current?.click()}>{t('transfer.chooseFile')}</button>
            {file && <span className="transfer-filename">{file.name}</span>}
          </span>
          <input
            ref={fileRef}
            type="file"
            hidden
            accept=".zip,.json,application/zip,application/json"
            data-testid="import-file"
            onChange={(e) => { changed(setFile)(e.target.files?.[0] ?? null); e.target.value = '' }}
          />
        </Field>
        <fieldset className="transfer-target" disabled={busy}>
          <legend className="field-label">{t('transfer.target')}</legend>
          <div className="transfer-option">
            <label className="transfer-choice">
              <input type="radio" name="target" checked={mode === 'new'} onChange={() => changed(setMode)('new')} />
              <span>{t('transfer.asNew')}</span>
            </label>
            <input
              className="input mono transfer-key"
              value={key}
              maxLength={10}
              placeholder={t('transfer.newKeyHint')}
              aria-label={t('transfer.newKey')}
              disabled={mode !== 'new'}
              onChange={(e) => changed(setKey)(e.target.value.toUpperCase().replace(/[^A-Z0-9]/g, ''))}
            />
          </div>
          <label className="transfer-choice">
            <input type="radio" name="target" checked={mode === 'into'} onChange={() => changed(setMode)('into')} />
            <span>{t('transfer.into')}</span>
          </label>
          {mode === 'into' && (
            <div className="transfer-into">
              <Select
                ariaLabel={t('transfer.chooseProject')}
                value={into}
                placeholder={t('transfer.chooseProject')}
                disabled={busy}
                searchable={(projects.data?.length ?? 0) > 8}
                options={(projects.data ?? []).map((p) => ({ value: p.key, label: `${p.name} (${p.key})` }))}
                onChange={changed(setInto)}
              />
              <p className="muted small">{t('transfer.intoHint')}</p>
            </div>
          )}
        </fieldset>
        <ErrorNote error={error} />
        {report && <ReportView report={report} />}
        <div className="row-end">
          <button type="button" className="btn btn-ghost" onClick={onClose}>{t('app.cancel')}</button>
          <button className="btn btn-primary" disabled={!ready || busy}>
            {report ? t(busy ? 'transfer.running' : 'transfer.run') : t(busy ? 'transfer.checking' : 'transfer.check')}
          </button>
        </div>
      </form>
    </Modal>
  )
}

/** The dry run's report: target, counts per kind, people, changed keys and the writer's notes. */
function ReportView({ report: r }: { report: ImportReport }) {
  const t = useT()
  const rows = KINDS.flatMap((k) => {
    const c: ImportCount | undefined = r.counts[k]
    return c && c.created + c.updated + c.skipped > 0 ? [{ k, c }] : []
  })
  const names = (result: string, withLocal = false) =>
    r.users.filter((u) => u.result === result).map((u) => (withLocal && u.local ? `${u.name} (${u.local})` : u.name)).join(', ')
  const matched = names('matched', true)
  const created = names('created')
  const unmapped = names('unmapped')
  return (
    <div className="transfer-report" role="status">
      <p className="strong">
        {t(r.project_created ? 'transfer.willCreate' : 'transfer.willUpdate', { key: r.project_key, name: r.file_project.name })}
      </p>
      {rows.length > 0 && (
        <table className="table transfer-counts">
          <thead>
            <tr><th>{t('transfer.kind')}</th><th>{t('transfer.new')}</th><th>{t('transfer.changed')}</th><th>{t('transfer.skipped')}</th></tr>
          </thead>
          <tbody>
            {rows.map(({ k, c }) => (
              <tr key={k}>
                <td>{t(`transfer.k.${k}` as TKey)}</td><td>{c.created}</td><td>{c.updated}</td><td>{c.skipped}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {matched && <p className="small">{t('transfer.matched', { names: matched })}</p>}
      {created && <p className="small">{t('transfer.newUsers', { names: created })}</p>}
      {unmapped && <p className="small muted">{t('transfer.unmapped', { names: unmapped })}</p>}
      {r.key_changes.length > 0 && <p className="small">{t('transfer.keyChanges', { changes: keyChangesText(r.key_changes) })}</p>}
      {r.warnings.length > 0 && (
        <details className="small muted">
          <summary>{t('transfer.warnings', { n: r.warnings.length })}</summary>
          <ul>{r.warnings.map((w, i) => <li key={i}>{w}</li>)}</ul>
        </details>
      )}
    </div>
  )
}

/**
 * "WEB-… → COPY-… (14)" when only the project key changed (numbers kept), else the single changes
 * (the first ten).
 */
export function keyChangesText(changes: { old: string; new: string }[]): string {
  const prefix = (k: string) => k.slice(0, k.lastIndexOf('-'))
  const num = (k: string) => k.slice(k.lastIndexOf('-'))
  const [first] = changes
  if (first && changes.every((c) => num(c.old) === num(c.new) && prefix(c.old) === prefix(first.old) && prefix(c.new) === prefix(first.new))) {
    return `${prefix(first.old)}-… → ${prefix(first.new)}-… (${changes.length})`
  }
  const shown = changes.slice(0, 10).map((c) => `${c.old} → ${c.new}`).join(', ')
  return changes.length > 10 ? `${shown}, … (+${changes.length - 10})` : shown
}
