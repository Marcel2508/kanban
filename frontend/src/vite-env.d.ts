/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** Public source-code URL shown in the UI (AGPL §13); see src/app/meta.ts. */
  readonly VITE_SOURCE_URL?: string
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}

/** package.json version, injected via `define` in vite.config.ts. */
declare const __APP_VERSION__: string
