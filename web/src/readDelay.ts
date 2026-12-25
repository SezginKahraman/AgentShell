import { useEffect, useState } from 'react'

// READ_MS yeni görünen bir kartın onay düğmesinin kapalı kaldığı süredir: okunmamış metin, başka yere giden tıklamanın altına gelmesin.
export const READ_MS = 1500

// useReadDelay kart görününce ve what değişince READ_MS kadar false döner.
export function useReadDelay(what?: string): boolean {
  const [ready, setReady] = useState(false)
  useEffect(() => { setReady(false); const timer = window.setTimeout(() => setReady(true), READ_MS); return () => window.clearTimeout(timer) }, [what])
  return ready
}
