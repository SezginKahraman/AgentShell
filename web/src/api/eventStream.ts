import type { Notice } from '../notices'

// Tarayıcı bir adrese en çok altı bağlantı açar ve her panel sekmesi /api/events için birini sürekli tutardı: yedinci sekme açılmıyordu.
// Artık tarayıcı başına tek bağlantı vardır: kilidi alan sekme dinler, gelenleri ötekilere kanaldan geçirir; o sekme kapanınca sıradaki devralır.

const TYPES = ['run', 'catalog', 'runtime', 'agent', 'lounge', 'favorites', 'flows', 'marketplace', 'connectors_changed', 'connector_call', 'connector_approval', 'message']

type Shared = { event: string } | { notice: Notice }

// openStream sunucuya bağlanır. Sunucu yeniden başlayınca EventSource kendiliğinden yeniden bağlanır; aradaki olaylar kaçtığı için 'reconnect' bildirilir.
function openStream(url: string, emit: (shared: Shared) => void, resumed: boolean) {
  const source = new EventSource(url)
  let opened = resumed
  source.onopen = () => {
    if (opened) emit({ event: 'reconnect' })
    opened = true
  }
  for (const type of TYPES) source.addEventListener(type, () => emit({ event: type }))
  source.addEventListener('notice', event => emit({ notice: JSON.parse((event as MessageEvent<string>).data) as Notice }))
  return () => source.close()
}

// subscribeEvents olayları dinler. onNotice verilirse bağlantı bildirim gösterebildiğini söyler; bildirimi yalnız bağlantıyı tutan sekme gösterir.
export function subscribeEvents(listener: (event?: string) => void, onNotice?: (notice: Notice) => void): () => void {
  const [onChange, stop] = heldWhileHidden(listener)
  const leave = connect(onChange, onNotice)
  return () => { stop(); leave() }
}

// heldWhileHidden arkada duran sekmenin olaylarını biriktirir, sekme öne gelince her türü bir kez bildirir: her olayda bütün sekmeler listeleri yeniden okumasın.
function heldWhileHidden(listener: (event?: string) => void) {
  const held = new Set<string | undefined>()
  const show = () => {
    if (document.hidden) return
    const events = [...held]
    held.clear()
    events.forEach(event => listener(event))
  }
  document.addEventListener('visibilitychange', show)
  const onChange = (event?: string) => { if (document.hidden) held.add(event); else listener(event) }
  return [onChange, () => document.removeEventListener('visibilitychange', show)] as const
}

function connect(onChange: (event?: string) => void, onNotice?: (notice: Notice) => void): () => void {
  const url = onNotice ? '/api/events?notify=web' : '/api/events'
  const deliver = (shared: Shared) => { if ('notice' in shared) onNotice?.(shared.notice); else onChange(shared.event) }
  if (typeof BroadcastChannel === 'undefined' || !navigator.locks) return openStream(url, deliver, false)

  // Ad adresle birliktedir: bildirim izni verilince yalnız o sekme yenilenir, eski sekmeler bildirimsiz bağlantıyı paylaşmayı sürdürür. En çok iki bağlantı olur.
  const name = `agentshell ${url}`
  const channel = new BroadcastChannel(name)
  channel.onmessage = event => onChange((event.data as { event: string }).event)
  const leaving = new AbortController()
  let release = () => {}
  const asked = Date.now()
  navigator.locks.request(name, { signal: leaving.signal }, () => new Promise<void>(done => {
    // Kilidi bekleyerek alan sekme bir başkasından devralıyordur: aradaki olaylar kaçmış olabilir.
    const close = openStream(url, shared => {
      deliver(shared)
      if ('event' in shared) channel.postMessage(shared)
    }, Date.now() - asked > 1000)
    release = () => { close(); done() }
  })).catch(() => undefined) // sekme sırasını beklerken kapandı
  return () => { leaving.abort(); release(); channel.close() }
}

const HIDDEN_MS = 10_000

// whileVisible sayfa görünürken bağlı kalır: arkada duran sohbet sekmeleri bağlantıları tüketmesin. Geri dönünce onReturn aradaki değişikliği okur.
export function whileVisible(connect: () => () => void, onReturn: () => void): () => void {
  let close: (() => void) | null = connect()
  let timer = 0
  const change = () => {
    window.clearTimeout(timer)
    if (document.hidden) timer = window.setTimeout(() => { close?.(); close = null }, HIDDEN_MS)
    else if (!close) { close = connect(); onReturn() }
  }
  document.addEventListener('visibilitychange', change)
  change() // arka planda açılan sekme de bırakır
  return () => { document.removeEventListener('visibilitychange', change); window.clearTimeout(timer); close?.() }
}
