import { useEffect, useRef, useState } from 'react'

// READ_MS yeni görünen bir kartın onay düğmesinin kapalı kaldığı süredir: okunmamış metin, başka yere giden tıklamanın altına gelmesin.
export const READ_MS = 1500

// SETTLE_MS yeni görünen ya da yer değiştiren düğmenin tık almadığı süredir; insan bu sürede okuyup basamaz, bu yüzden bekleme olarak hissedilmez.
const SETTLE_MS = 400

// useSettled what değiştiğinden beri SETTLE_MS geçtiyse true dönen bir işlev verir.
export function useSettled(what: string): () => boolean {
  const at = useRef(0)
  useEffect(() => { at.current = performance.now() }, [what])
  return () => performance.now() - at.current > SETTLE_MS
}

// useReadDelay kart görününce ve what değişince READ_MS kadar false döner.
export function useReadDelay(what?: string): boolean {
  const [ready, setReady] = useState(false)
  useEffect(() => { setReady(false); const timer = window.setTimeout(() => setReady(true), READ_MS); return () => window.clearTimeout(timer) }, [what])
  return ready
}
