import { useEffect, useState } from 'react'
import { RefreshCw } from 'lucide-react'
import { banner, button, buttonSmall, cn } from './ui'

const ENTRY = /\/assets\/index-[\w-]+\.js/
const CHECK_MS = 5 * 60_000

// loadedEntry bu sekmenin çalıştırdığı derlemenin dosyasıdır (geliştirme sunucusunda yoktur).
const loadedEntry = () => [...document.querySelectorAll('script[src]')].map(script => script.getAttribute('src')?.match(ENTRY)?.[0]).find(Boolean)

// useNewVersion sunucudaki derleme bu sekmedekinden farklıysa true döner. signal her değiştiğinde (sunucuya yeniden bağlanınca), sekmeye dönünce ve beş dakikada bir bakar.
export function useNewVersion(signal: number): boolean {
  const [stale, setStale] = useState(false)
  useEffect(() => {
    const loaded = loadedEntry()
    if (!loaded || stale) return
    let live = true
    const check = async () => {
      try {
        const served = (await (await fetch('/', { cache: 'no-store' })).text()).match(ENTRY)?.[0]
        if (live && served && served !== loaded) setStale(true)
      } catch { /* sunucu kapalı: bağlanınca yeniden bakılır */ }
    }
    const onVisible = () => { if (document.visibilityState === 'visible') void check() }
    void check()
    const timer = window.setInterval(() => void check(), CHECK_MS)
    document.addEventListener('visibilitychange', onVisible)
    return () => { live = false; window.clearInterval(timer); document.removeEventListener('visibilitychange', onVisible) }
  }, [signal, stale])
  return stale
}

export function VersionBanner({ signal }: { signal: number }) {
  if (!useNewVersion(signal)) return null
  return <div role="status" data-testid="version-banner" className={cn(banner, 'border-blue-border bg-blue-soft text-blue-text')}><span className="flex-1"><strong>AgentShell güncellendi.</strong> Bu sekme eski sürümü gösteriyor.</span><button type="button" className={cn(button, buttonSmall)} onClick={() => window.location.reload()}><RefreshCw />Yenile</button></div>
}
