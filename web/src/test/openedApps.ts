import { vi } from 'vitest'

// openedApps uygulama adreslerini (vscode://, claude://) yakalar: jsdom adres değiştiremediği için Mac uygulamasının yolu (yeni pencere isteği) izlenir.
export function openedApps() {
  vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('AgentShellMac')
  const open = vi.spyOn(window, 'open').mockReturnValue(null)
  return () => open.mock.calls.map(([url]) => String(url))
}
