import { useCallback, useEffect, useState } from 'react'
import type { AgentShellApi } from './api/client'
import { cn, field } from './ui'

const CHOICES = [7, 14, 30, 90, 0]
const label = (days: number) => days ? `${days} gün` : 'Hiç silme'

const space = (bytes: number) => bytes >= 1e9 ? `${(bytes / 1e9).toLocaleString('tr-TR', { maximumFractionDigits: 1 })} GB` : `${Math.round(bytes / 1e6)} MB`

// RunRetentionSetting biten çalıştırma kayıtlarının ne kadar saklanacağını seçtirir. Süreyi kısaltmak kayıt sildiği için önce sorulur.
export function RunRetentionSetting({ api }: { api: Pick<AgentShellApi, 'getSettings' | 'updateSettings' | 'runStorage'> }) {
  const [days, setDays] = useState<number | null>(null)
  const [storage, setStorage] = useState<{ runs: number; run_bytes: number } | null>(null)
  const [asked, setAsked] = useState<number | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const measure = useCallback(() => api.runStorage().then(setStorage).catch(() => undefined), [api])
  useEffect(() => {
    api.getSettings().then(settings => setDays(settings.run_retention_days ?? 30)).catch(reason => setError(reason instanceof Error ? reason.message : 'Ayar okunamadı'))
    void measure()
  }, [api, measure])
  const save = async (next: number) => {
    setBusy(true); setError('')
    try {
      setDays((await api.updateSettings({ run_retention_days: next })).run_retention_days ?? next)
      setAsked(null)
      window.setTimeout(() => void measure(), 3000) // silme arkada sürer
    } catch (reason) { setError(reason instanceof Error ? reason.message : 'Kaydedilemedi') } finally { setBusy(false) }
  }
  const shorter = (next: number) => next > 0 && (!days || next < days)
  return <div className="flex flex-wrap items-center gap-x-6 gap-y-4 px-6 py-5" data-testid="run-retention">
    <div className="flex min-w-0 flex-[1_1_360px] flex-col gap-1">
      <label htmlFor="run-retention" className="text-[14px] leading-5 font-semibold">Biten çalıştırmalar ne kadar saklansın</label>
      <small className="text-[13px] leading-[19px] text-muted">Süresi dolanın kaydı ve günlüğü kendiliğinden silinir. Çalışanlar ve her komutun son çalıştırması kalır.{storage && ` Şu an ${storage.runs.toLocaleString('tr-TR')} kayıt, ${space(storage.run_bytes)}.`}</small>
      {error && <span role="alert" className="text-[13px] leading-[19px] text-red-text">{error}</span>}
      {asked !== null && <span role="alert" className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[13px] leading-[19px] text-amber-text">{asked} günden eski kayıtlar şimdi silinir, geri gelmez.
        <button type="button" className="cursor-pointer border-0 bg-transparent p-0 font-semibold text-red-text hover:underline" disabled={busy} onClick={() => void save(asked)}>Sil</button>
        <button type="button" className="cursor-pointer border-0 bg-transparent p-0 font-semibold text-secondary hover:underline" disabled={busy} onClick={() => setAsked(null)}>Vazgeç</button></span>}
    </div>
    <select id="run-retention" className={cn(field, 'w-36')} disabled={days === null || busy} value={asked ?? days ?? 30} onChange={event => { const next = Number(event.target.value); if (next === days) setAsked(null); else if (shorter(next)) setAsked(next); else void save(next) }}>
      {CHOICES.map(choice => <option key={choice} value={choice}>{label(choice)}</option>)}
    </select>
  </div>
}
