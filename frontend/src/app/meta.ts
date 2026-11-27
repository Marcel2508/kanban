// Build/app metadata.

/**
 * Where the source code of this instance is published. Required by the AGPL-3.0 (§13): users
 * interacting with the app over a network must be able to get its source. Forks and modified
 * deployments MUST point this to their own repository — set VITE_SOURCE_URL at build time
 * (e.g. `VITE_SOURCE_URL=https://git.example.com/you/kanboard npm run build`).
 */
export const SOURCE_URL: string = import.meta.env.VITE_SOURCE_URL || 'https://git.marcel-aust.de/marcel.aust/kanboard'

/** App version from package.json (injected by vite.config.ts). */
export const APP_VERSION: string = __APP_VERSION__
