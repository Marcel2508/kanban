/// <reference types="vitest/config" />
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import pkg from './package.json' with { type: 'json' }

// Node's process, without pulling all of @types/node into the app's type check.
declare const process: { env: Record<string, string | undefined> }

export default defineConfig({
  plugins: [react()],
  // APP_VERSION: release builds pass the git tag (without the leading v); else package.json.
  define: { __APP_VERSION__: JSON.stringify(process.env.APP_VERSION || pkg.version) },
  server: {
    port: 5173,
    proxy: {
      '/api': { target: 'http://localhost:8080', changeOrigin: false },
      '/mcp': { target: 'http://localhost:8080', changeOrigin: false },
    },
  },
  build: { outDir: 'dist', emptyOutDir: true, chunkSizeWarningLimit: 1200 },
  test: { environment: 'node', include: ['src/**/*.test.{ts,tsx}'] },
})
