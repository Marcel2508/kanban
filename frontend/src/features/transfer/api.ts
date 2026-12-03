import { api, seg } from '../../api'

/** Download URL of a project's export: one ZIP file (project.json + attachments). Owners and admins. */
export const exportUrl = (projectKey: string) => `/api/projects/${seg(projectKey)}/export`

export interface ImportCount {
  created: number
  updated: number
  skipped: number
}

/** What an import did (or, as a dry run, would do). Warnings are English developer texts. */
export interface ImportReport {
  dry_run: boolean
  project_key: string
  project_created: boolean
  counts: Partial<Record<string, ImportCount>>
  users: { name: string; email?: string; result: 'matched' | 'created' | 'unmapped' | 'skipped'; local?: string }[]
  key_changes: { old: string; new: string }[]
  warnings: string[]
  file_project: { key: string; name: string }
}

/**
 * Where the file goes: `into` an existing project holding an earlier import of it (updated), else a
 * new project with `key` (empty: the file's key).
 */
export type ImportTarget = { into: string } | { key: string }

/** Admins: import a project file (ZIP from the export, or a bare JSON bundle). */
export function importProject(file: File, target: ImportTarget, dryRun: boolean) {
  const form = new FormData()
  form.append('file', file)
  if (dryRun) form.append('dry_run', '1')
  if ('into' in target) form.append('into', target.into)
  else if (target.key.trim()) form.append('key', target.key.trim())
  return api<ImportReport>('/admin/import', { method: 'POST', form })
}
