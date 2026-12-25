import { SquareArrowOutUpRight } from 'lucide-react'
import type { ChatApp } from './types'

const PLACES = { vscode: "VS Code'da", desktop: "Claude Desktop'ta" }

// inApp "VS Code'da aç" gibi yazıların yer bölümüdür. Terminaldeki, paneldeki ve arka plandaki sohbetin açılacak penceresi yoktur: boş döner.
export const inApp = (app?: ChatApp): string => app && app !== 'terminal' ? PLACES[app] : ''

// openLabel sohbeti uygulamasında sürdüren düğmenin yazısıdır; açılacak pencere yoksa düğme devam komutunu kopyalar.
export const openLabel = (app?: ChatApp): string => inApp(app) ? `${inApp(app)} aç` : 'Devam komutunu kopyala'

// openInApp sohbeti uygulamasında açar; orada zaten açıksa uygulama o sohbete gider. Mac uygulaması dış adresleri yalnız yeni pencere isteğinde açar.
export function openInApp(sessionID: string, app: ChatApp = 'vscode') {
  const id = encodeURIComponent(sessionID)
  const url = app === 'desktop' ? `claude://resume?session=${id}` : `vscode://anthropic.claude-code/open?session=${id}`
  if (navigator.userAgent.includes('AgentShellMac')) window.open(url, '_blank')
  else window.location.assign(url)
}

export function OpenInAppButton({ id, name, app, className }: { id: string; name: string; app?: ChatApp; className?: string }) {
  const place = inApp(app)
  if (!place) return null
  return <button type="button" aria-label={`${name} sohbetini ${place} aç`} title={`${place} aç`} className={className} onClick={() => openInApp(id, app)}><SquareArrowOutUpRight /></button>
}
