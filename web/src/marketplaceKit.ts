import type { ConnectorCall, MarketplaceErrorBody, MarketplaceInstanceStatus, MarketplaceInstall, MarketplaceInstallStatus, MarketplaceManifest, MarketplaceOutput, MarketplaceParameter, MarketplacePackage } from './types'

// Pazar yeri sayfalarının saf yardımcıları: süzgeçler, durum etiketleri, parametre formunun istek gövdesine çevrilmesi ve sunucu hatalarının okunur hâle getirilmesi.

export type TypeFilter = '' | 'app' | 'mcp' | 'catalog'
export type TrustFilter = '' | 'verified' | 'unverified'

export const typeLabel: Record<string, string> = { app: 'Uygulama', mcp: 'MCP', catalog: 'Katalog' }
export const trustLabel = (verified: boolean) => (verified ? 'Doğrulanmış' : 'Doğrulanmamış')
// UNVERIFIED_WARNING doğrulanmamış bir paketin kurulum sayfasındaki belirgin uyarısıdır (sunucu da aynı metni sabit gönderir).
export const UNVERIFIED_WARNING = 'Doğrulanmamış kaynak: bu paketi AgentShell ya da ekibin denetlemedi. Ne çalışacağını aşağıda kontrol et.'

// filterPackages arama kutusunu (ad, başlık, açıklama, etiket), tür ve güven süzgecini birlikte uygular.
export function filterPackages(packages: MarketplacePackage[], query: string, type: TypeFilter, trust: TrustFilter): MarketplacePackage[] {
  const needle = query.trim().toLowerCase()
  return packages.filter(item => {
    if (type && !(item.types ?? []).includes(type)) return false
    if (trust === 'verified' && !item.verified) return false
    if (trust === 'unverified' && item.verified) return false
    if (!needle) return true
    return `${item.name} ${item.title} ${item.description ?? ''} ${(item.tags ?? []).join(' ')}`.toLowerCase().includes(needle)
  })
}

export const instanceStatusLabel: Record<MarketplaceInstanceStatus, string> = { installing: 'Kuruluyor', ready: 'Hazır', not_ready: 'Hazır değil', failed: 'Başarısız', disabled: 'Devre dışı' }
export const installStatusLabel: Record<MarketplaceInstallStatus, string> = { pending: 'Onay bekliyor', approved: 'Onaylandı', rejected: 'Reddedildi', failed: 'Başarısız' }
export const statusTone: Record<MarketplaceInstanceStatus, string> = {
  installing: 'border-blue-border bg-blue-soft text-blue-text',
  ready: 'border-green-border bg-green-soft text-green-strong',
  not_ready: 'border-amber-border bg-amber-soft text-amber-text',
  failed: 'border-red-border bg-red-soft text-red-text',
  disabled: 'border-line bg-chip text-secondary',
}

// shortDigest özeti "sha256:" önekiyle ve ilk 12 karakterle gösterir.
export function shortDigest(digest: string | undefined): string {
  if (!digest) return ''
  const [algorithm, value] = digest.includes(':') ? digest.split(':', 2) : ['sha256', digest]
  return `${algorithm}:${value.slice(0, 12)}`
}

// requesterLabel isteği kimin açtığını okunur yazar: "ajan:Claude Code" -> "Ajan: Claude Code", "panel" -> "Panel".
export function requesterLabel(requestedBy: string): string {
  if (requestedBy.startsWith('ajan:')) return `Ajan: ${requestedBy.slice(5).trim() || 'bilinmeyen'}`
  if (requestedBy === 'panel') return 'Panel'
  return requestedBy || 'Bilinmeyen'
}

// authoringPath bir yazım kiti onayının (deneme çalıştırması ya da deneme kurulumu) pazar yeri alt yoludur.
export const authoringPath = (id: string) => `authoring/${encodeURIComponent(id)}`

// packagePath bir paketin pazar yeri alt yolunu verir: packages/<kaynak>/<yayıncı>/<ad>.
export const packagePath = (source: string, name: string) => `packages/${encodeURIComponent(source)}/${name.split('/').map(encodeURIComponent).join('/')}`

// parsePackagePath packages/<kaynak>/<yayıncı>/<ad> yolunu çözer; biçim tutmazsa null.
// safeDecode biçimsiz % dizisinde (elle yazılmış adres) hata atmaz; çözülemeyen parça olduğu gibi kalır.
const safeDecode = (value: string) => { try { return decodeURIComponent(value) } catch { return value } }

// Doğrulanmamış dış kaynaklarda (dockerhub, mcpregistry) paket adı üç parçalıdır (dockerhub/<ad alanı>/<imaj>); diğer kaynaklarda iki parçalı (<yayıncı>/<ad>).
export const externalSources = ['dockerhub', 'mcpregistry']
export const isExternalSource = (source: string) => externalSources.includes(source)

export function parsePackagePath(rest: string): { source: string; name: string } | null {
  const parts = rest.split('/')
  if (parts.length < 4 || parts[0] !== 'packages' || parts.some(part => part === '')) return null
  const source = safeDecode(parts[1])
  const segments = parts.slice(2).map(safeDecode)
  if (segments.length !== (isExternalSource(source) ? 3 : 2)) return null
  return { source, name: segments.join('/') }
}

export type MarketplaceView =
  | { view: 'discover' }
  | { view: 'package'; source: string; name: string }
  | { view: 'installed' }
  | { view: 'instance'; id: string; approval?: string }
  | { view: 'update'; id: string }
  | { view: 'sources' }
  | { view: 'install'; id: string }
  | { view: 'authoring'; id: string }

// parseMarketplaceRest /marketplace/ sonrası yolu görünüme çevirir; bilinmeyen yol Keşfet'tir.
export function parseMarketplaceRest(rest: string): MarketplaceView {
  const clean = rest.replace(/^\/+|\/+$/g, '')
  if (clean === 'installed') return { view: 'installed' }
  if (clean === 'sources') return { view: 'sources' }
  const update = clean.match(/^installed\/([^/]+)\/update$/)
  if (update) return { view: 'update', id: safeDecode(update[1]) }
  const instance = clean.match(/^installed\/([^/]+)(?:\/approvals\/([^/]+))?$/)
  if (instance) return { view: 'instance', id: safeDecode(instance[1]), ...(instance[2] ? { approval: safeDecode(instance[2]) } : {}) }
  const install = clean.match(/^installs\/([^/]+)$/)
  if (install) return { view: 'install', id: safeDecode(install[1]) }
  const authoring = clean.match(/^authoring\/([^/]+)$/)
  if (authoring) return { view: 'authoring', id: safeDecode(authoring[1]) }
  const pack = parsePackagePath(clean)
  if (pack) return { view: 'package', ...pack }
  return { view: 'discover' }
}

// sidebarSection kenar çubuğunda hangi bağlantının seçili görüneceğini verir (paket ve kurulum sayfaları Keşfet'e bağlıdır).
export function sidebarSection(rest: string): 'discover' | 'installed' | 'sources' {
  const view = parseMarketplaceRest(rest).view
  if (view === 'installed' || view === 'instance' || view === 'update') return 'installed'
  if (view === 'sources') return 'sources'
  return 'discover'
}

// ParamValues form durumudur: gizli olmayanlar metin olarak; gizliler yalnız form açıkken bellekte durur ve istek gövdesine bu modül dışında hiç yazılmaz.
export interface ParamForm { values: Record<string, string>; secrets: Record<string, string>; generate: Record<string, boolean> }

// initialForm açık parametreleri istekteki/kurulu değerle ya da varsayılanla doldurur; gizli alanlar boş başlar, "üret" seçeneği olanlar üret kipinde başlar.
export function initialForm(parameters: MarketplaceParameter[] | undefined, current: Record<string, string> | undefined): ParamForm {
  const form: ParamForm = { values: {}, secrets: {}, generate: {} }
  for (const param of parameters ?? []) {
    if (param.type === 'secret') {
      form.secrets[param.name] = ''
      form.generate[param.name] = !!param.generate
    } else {
      const value = current?.[param.name] ?? (param.default === undefined ? '' : String(param.default))
      form.values[param.name] = value
    }
  }
  return form
}

// buildApproveBody formu onay isteğinin gövdesine çevirir: gizli olmayanlar params'a, doldurulmuş gizliler secrets'a gider; "üret" açık ve boş bırakılan gizli hiç gönderilmez
// (sunucu üretir). Gizli değerler yalnız onay ve parametre değiştirme uçlarına gider; ajan tarafı uçlarına bu gövde hiç kurulmaz.
export function buildApproveBody(parameters: MarketplaceParameter[] | undefined, form: ParamForm): { params: Record<string, string>; secrets: Record<string, string> } {
  const params: Record<string, string> = {}
  const secrets: Record<string, string> = {}
  for (const param of parameters ?? []) {
    if (param.type === 'secret') {
      const value = form.secrets[param.name] ?? ''
      if (form.generate[param.name] && !value) continue
      if (value) secrets[param.name] = value
    } else {
      const value = form.values[param.name]
      if (value !== undefined && value !== '') params[param.name] = value
    }
  }
  return { params, secrets }
}

// missingRequired formda boş kalmış zorunlu alanları verir (gizli: üret kapalı ve boşsa; diğerleri: required ve varsayılansız boşsa).
export function missingRequired(parameters: MarketplaceParameter[] | undefined, form: ParamForm, existingSecrets: string[] = []): string[] {
  const missing: string[] = []
  for (const param of parameters ?? []) {
    if (param.type === 'secret') {
      if (!form.generate[param.name] && !form.secrets[param.name] && !existingSecrets.includes(param.name)) missing.push(param.name)
    } else if (param.required && !form.values[param.name]) missing.push(param.name)
  }
  return missing
}

// generateSecret tarayıcının güvenli rastgele kaynağından harf-rakam bir değer üretir ("üret" düğmesi alanı doldurmak isteyenler içindir).
export function generateSecret(length = 24): string {
  const alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789'
  const bytes = new Uint8Array(length)
  crypto.getRandomValues(bytes)
  return Array.from(bytes, byte => alphabet[byte % alphabet.length]).join('')
}

export interface ShownError { message: string; details: string[]; changed: boolean }

// describeError sunucu hatasını (409 paket değişti, 422 sorunlar/eksik/karşılanmayan) alan yollarıyla birlikte okunur hâle getirir.
export function describeError(error: unknown): ShownError {
  const err = error as (Error & { status?: number; body?: MarketplaceErrorBody }) | undefined
  const body = err?.body
  const details: string[] = []
  for (const problem of body?.problems ?? []) details.push(problem.path ? `${problem.path}: ${problem.message}` : problem.message)
  if (body?.missing?.length) details.push(`Eksik parametre: ${body.missing.join(', ')}`)
  if (body?.unmet?.length) details.push(`Karşılanmayan gereksinim: ${body.unmet.join(', ')}`)
  const changed = err?.status === 409
  return { message: changed ? 'Paket değişti, yeniden incele.' : err?.message || 'İşlem tamamlanamadı', details, changed }
}

// outputValue bir bağlantı çıktısının gösterilen değerini verir: gizliyse ve açılmadıysa maske, açıldıysa gerçek değer.
export function outputValue(output: MarketplaceOutput, revealed: Record<string, string> | null): string {
  if (!output.secret) return output.value
  return revealed ? revealed[output.name] ?? output.value : '•••'
}

// pendingInstalls bekleyen istekleri verir (Agents sayfasındaki "senden bekleyen" sayısına katılır).
export const pendingOf = (installs: MarketplaceInstall[]) => installs.filter(item => item.status === 'pending')

// permissionRows manifestin izinlerini etiketli satırlara çevirir.
export function permissionRows(manifest: MarketplaceManifest | undefined): { label: string; items: string[] }[] {
  const permissions = manifest?.permissions
  return [
    { label: 'Dosya sistemi', items: permissions?.filesystem ?? [] },
    { label: 'Komut çalıştırma', items: permissions?.exec ?? [] },
    { label: 'Ağ', items: permissions?.network ?? [] },
  ]
}

// MCP bağlayıcısı durumu (sunucu sözcükleri) ve görünümü: kurulu örnek rozetiyle aynı tonlar.
export const connectorStatusLabel: Record<string, string> = { connecting: 'Bağlanıyor', checking: 'Denetleniyor', ready: 'Hazır', not_ready: 'Hazır değil', restarting: 'Yeniden başlatılıyor', disabled: 'Devre dışı', stopped: 'Durduruldu' }
export const connectorStatusTone = (status: string): string => {
  if (status === 'ready') return statusTone.ready
  if (status === 'disabled') return statusTone.disabled
  if (status === 'stopped') return statusTone.failed
  if (status === 'not_ready' || status === 'restarting') return statusTone.not_ready
  return statusTone.installing
}
export const exposureLabel: Record<string, string> = { direct: 'Doğrudan', on_demand: 'İsteğe bağlı' }

// Çağrı durumları (sunucu sözcükleri) ve tonları.
export const callStatusLabel: Record<string, string> = { ok: 'Tamam', error: 'Hata', timeout: 'Zaman aşımı', denied: 'Reddedildi', approval_timeout: 'Onay süresi doldu', unavailable: 'Kullanılamadı' }
export const callTone = (call: Pick<ConnectorCall, 'status' | 'is_error'>): string => {
  if (call.status === 'ok' && !call.is_error) return statusTone.ready
  if (call.status === 'denied' || call.status === 'approval_timeout') return statusTone.not_ready
  return statusTone.failed
}
export const callStatusText = (call: Pick<ConnectorCall, 'status' | 'is_error'>): string => (call.status === 'ok' && call.is_error ? 'Hata döndü' : callStatusLabel[call.status] ?? call.status)

// CallSummary çağrı kaydındaki gizlenmiş argüman özetidir: metin, gizlenen alan sayısı, kısaltılan metin sayısı, özetin kendisinin kısaltılıp kısaltılmadığı.
export interface CallSummary { text: string; hidden: number; truncatedStrings: number; clipped: boolean }
export function parseCallSummary(raw: string | undefined): CallSummary {
  const empty: CallSummary = { text: '', hidden: 0, truncatedStrings: 0, clipped: false }
  if (!raw) return empty
  try {
    const doc = JSON.parse(raw) as { args?: unknown; preview?: unknown; truncated?: boolean; hidden_fields?: number; truncated_strings?: number }
    if (!doc || typeof doc !== 'object') return { ...empty, text: raw }
    const hidden = Number(doc.hidden_fields) || 0
    const truncatedStrings = Number(doc.truncated_strings) || 0
    if (doc.truncated) return { text: typeof doc.preview === 'string' ? doc.preview : JSON.stringify(doc.preview ?? ''), hidden, truncatedStrings, clipped: true }
    const args = doc.args
    const noArgs = args === undefined || args === null || (typeof args === 'object' && Object.keys(args as object).length === 0)
    return { text: noArgs ? '' : JSON.stringify(args), hidden, truncatedStrings, clipped: false }
  } catch { return { ...empty, text: raw.slice(0, 200) } }
}

// mergeCalls canlı gelen ilk sayfayı mevcut listeyle birleştirir: kimliğe göre tekilleştirir, en yeni üstte.
export function mergeCalls(existing: ConnectorCall[], fresh: ConnectorCall[]): ConnectorCall[] {
  const seen = new Set(fresh.map(call => call.id))
  return [...fresh, ...existing.filter(call => !seen.has(call.id))].sort((a, b) => b.id - a.id)
}

// secondsLeft bir onayın kalan saniyesidir (süresi geçmişse 0); countdownLabel "d:ss" yazar.
export function secondsLeft(expiresAt: string, now: number): number {
  const end = new Date(expiresAt).getTime()
  return Number.isNaN(end) ? 0 : Math.max(0, Math.ceil((end - now) / 1000))
}
export const countdownLabel = (seconds: number) => `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`

// approvalPath bir onay kartına giden pazar yeri alt yoludur (kurulu örnek sayfası, kart öne alınır).
export const approvalPath = (instanceID: string, approvalID: string) => `installed/${encodeURIComponent(instanceID)}/approvals/${encodeURIComponent(approvalID)}`

// createDebounced art arda gelen olayları tek bir çağrıya indirir: ilk olaydan ms sonra fn bir kez çalışır (araya giren olaylar aynı çağrıya katılır). cancel bekleyeni iptal eder.
export function createDebounced(fn: () => void, ms: number): { call: () => void; cancel: () => void } {
  let timer: ReturnType<typeof setTimeout> | undefined
  return {
    call: () => { if (timer === undefined) timer = setTimeout(() => { timer = undefined; fn() }, ms) },
    cancel: () => { if (timer !== undefined) { clearTimeout(timer); timer = undefined } },
  }
}

// EVENT_DEBOUNCE_MS canlı olayların liste yenilemesini toplama süresidir.
export const EVENT_DEBOUNCE_MS = 300

// updatePath bir örneğin güncelleme sayfasının pazar yeri alt yoludur.
export const updatePath = (instanceID: string) => `installed/${encodeURIComponent(instanceID)}/update`

// updateLabel güncelleme rozetinin ve düğmesinin ayrıntı metnidir.
export const updateLabel = (current: string, update: { version: string; same_version: boolean }) => (update.same_version ? 'Aynı sürüm, içerik değişmiş' : `v${current} → v${update.version}`)

export const diffKindLabel: Record<string, string> = { added: 'Eklendi', removed: 'Kaldırıldı', changed: 'Değişti' }
export const diffKindMark: Record<string, string> = { added: '+', removed: '−', changed: '~' }
