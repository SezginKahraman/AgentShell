import { defineConfig } from '@playwright/test'

const environment = globalThis as typeof globalThis & { process?: { env?: Record<string, string | undefined> } }
const port = Number(environment.process?.env?.AGENTSHELL_E2E_PORT ?? 4173)

// Demo verisindeki izin isteği kapatılmış sayılır: yoksa penceresi her testte sayfanın önünde durur. Pencerenin kendi testi bu kaydı siler.
const storageState = { cookies: [], origins: [{ origin: `http://127.0.0.1:${port}`, localStorage: [{ name: 'agentshell.asks.closed', value: '["perm-1"]' }] }] }

export default defineConfig({
  testDir: './e2e',
  use: { baseURL: `http://127.0.0.1:${port}`, browserName: 'chromium', storageState, permissions: ['clipboard-read', 'clipboard-write'] },
  webServer: { command: `VITE_DEMO_MODE=true npm run dev -- --host 127.0.0.1 --port ${port}`, port, reuseExistingServer: true },
})
