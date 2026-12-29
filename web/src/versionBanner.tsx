import { useEffect, useRef, useState } from 'react'
import { RefreshCw } from 'lucide-react'
import { reloadPanel } from './shortcuts'
import { banner, button, buttonSmall, cn } from './ui'

const ENTRY = /\/assets\/index-[\w-]+\.js/
const CHECK_MS = 5 * 60_000
const SAFE_MS = 2000
const RELOADED_KEY = 'agentshell.reloadedFor'

// loadedEntry bu sekmenin çalıştırdığı derlemenin dosyasıdır (geliştirme sunucusunda yoktur).
const loadedEntry = () => [...document.querySelectorAll('script[src]')].map(script => script.getAttribute('src')?.match(ENTRY)?.[0]).find(Boolean)

// useNewVersion sunucudaki derleme bu sekmedekinden farklıysa onun dosyasını, değilse boş döner. signal her değiştiğinde (sunucuya yeniden bağlanınca), sekmeye dönünce ve beş dakikada bir bakar.
export function useNewVersion(signal: number): string {
  const [stale, setStale] = useState('')
  useEffect(() => {
    const loaded = loadedEntry()
    if (!loaded || stale) return
    let live = true
    const check = async () => {
      try {
        const served = (await (await fetch('/', { cache: 'no-store' })).text()).match(ENTRY)?.[0]
        if (live && served && served !== loaded) setStale(served)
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

// midWork sayfa yenilenince ya da root kapanınca kaybolacak bir şey olduğunu söyler: dolu yazı kutusu, açık pencere ya da data-unsaved ile işaretli yer (eklenen dosya, seçilmiş cevap, yolda olan izin).
export const midWork = (root: ParentNode = document) => !!root.querySelector('[role=dialog], [role=alertdialog], [data-unsaved]') || [...root.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>('textarea, input:not([type=search], [type=checkbox], [type=radio])')].some(box => box.value.trim() !== '')

// firstReload aynı derleme için ikinci kez kendiliğinden yenilenmeyi önler: önbellek eski sayfayı verirse panel döngüye girmesin.
function firstReload(version: string): boolean {
  try {
    if (sessionStorage.getItem(RELOADED_KEY) === version) return false
    sessionStorage.setItem(RELOADED_KEY, version)
    return true
  } catch { return false }
}

// VersionBanner yeni sürüm gelince paneli kendiliğinden yeniler. Yarım kalmış iş varsa bitene kadar bekler, o sırada şerit görünür.
// hasDraft başka sayfada bekleyen, ekranda görünmeyen taslaktır.
export function VersionBanner({ signal, hasDraft, reload = reloadPanel }: { signal: number; hasDraft?: () => boolean; reload?: () => void }) {
  const version = useNewVersion(signal)
  const [tried, setTried] = useState(false)
  const latest = useRef({ hasDraft, reload })
  latest.current = { hasDraft, reload }
  useEffect(() => {
    if (!version) return
    const timer = window.setInterval(() => {
      if (midWork() || latest.current.hasDraft?.()) return
      window.clearInterval(timer)
      if (firstReload(version)) latest.current.reload()
      else setTried(true)
    }, SAFE_MS)
    return () => window.clearInterval(timer)
  }, [version])
  if (!version) return null
  return <div role="status" data-testid="version-banner" className={cn(banner, 'border-blue-border bg-blue-soft text-blue-text')}><span className="flex-1"><strong>AgentShell güncellendi.</strong> Bu pencere eski sürümü gösteriyor{tried ? '.' : '. Açık yazı ya da pencere kalmayınca kendiliğinden yenilenir.'}</span><button type="button" className={cn(button, buttonSmall)} onClick={reload}><RefreshCw />Yenile</button></div>
}
