// Build/app metadata.

/**
 * Where the source code of this instance is published. Required by the AGPL-3.0 (§13): users
 * interacting with the app over a network must be able to get its source. Forks and modified
 * deployments MUST point this to their own repository — set VITE_SOURCE_URL at build time
 * (e.g. `VITE_SOURCE_URL=https://git.example.com/you/kanboard npm run build`).
 */
export const SOURCE_URL: string = import.meta.env.VITE_SOURCE_URL || 'https://github.com/Marcel2508/kanban'

/** App version (injected by vite.config.ts): APP_VERSION at build time (the release tag or `git describe` output
 * without the leading "v", e.g. 1.2.0 or 1.2.0-3-gabc1234), else package.json's 0.0.0-dev. */
export const APP_VERSION: string = __APP_VERSION__

/** The version as shown to people: "v" before a version number, not before a bare commit hash. */
export function versionLabel(v: string): string {
  return /^\d/.test(v) ? `v${v}` : v
}
