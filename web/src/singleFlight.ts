// createSingleFlight bir yüklemeyi aynı anda en fazla bir kez çalıştırır. Yükleme sürerken gelen
// çağrıların hepsi, o yükleme bittikten sonra başlayan TEK bir yeni yüklemeye katılır. Böylece
// sonuçlar başlama sırasıyla uygulanır (eski yanıt yenisinin üstüne yazılamaz) ve sık gelen olaylar
// istek yağmuruna dönmez. Dönen söz, çağrıdan sonra başlamış bir yükleme bitince çözülür.
export function createSingleFlight(load: () => Promise<void>): () => Promise<void> {
  let running: Promise<void> | null = null
  let queued: Promise<void> | null = null
  const start = (): Promise<void> => {
    const current = load().finally(() => { if (running === current) running = null })
    running = current
    return current
  }
  return () => {
    if (!running) return start()
    if (!queued) queued = running.catch(() => undefined).then(() => { queued = null; return start() })
    return queued
  }
}
