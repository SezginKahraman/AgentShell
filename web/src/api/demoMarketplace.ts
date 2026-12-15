import { DemoConnectors } from './demoConnectors'
import type { MarketplaceExternalSource, MarketplaceLocalRoots, MarketplaceManifest, MarketplaceRecipeResult, MarketplaceUpdateInput, MarketplaceUpdatePlan, MarketplaceApproveInput, MarketplaceRegistry, MarketplaceRegistryInput, MarketplaceSources, MarketplaceDetail, MarketplaceInstall, MarketplaceInstance, MarketplaceObject, MarketplaceOutput, MarketplaceParameter, MarketplaceRequestInput, MarketplaceSearch, MarketplaceSheet, MarketplaceSource } from '../types'

// Demo pazar yeri: sunucusuz çalışır (Playwright ve demo kipi). Kurulum "installing" durumuna girer ve kısa süre sonra "ready" olur; gizli değerler yalnız bu sınıfta tutulur,
// ajan tarafı çağrılarına (istek açma) asla verilmez. Gerçek sunucunun hata biçimlerini (409 paket değişti, 422 eksik parametre) taklit eder.

const demoError = (message: string, status: number, body: Record<string, unknown> = {}) => Object.assign(new Error(message), { status, body: { error: message, ...body } })

const base = { source: 'builtin', source_label: 'Yerleşik', verified: true, valid: true, installable: true, problems: [] as { path: string; message: string }[] }

const postgresParams: MarketplaceParameter[] = [
  { name: 'DB_PASSWORD', type: 'secret', generate: true, length: 24, description: 'Veritabanı parolası. Kurulumda AgentShell rastgele üretir ve gizli saklar; panelde değiştirilebilir.' },
  { name: 'DB_USER', type: 'string', default: 'app', description: 'Veritabanı kullanıcısı.' },
  { name: 'DB_NAME', type: 'string', default: 'app', description: 'Oluşturulacak veritabanı.' },
]
const redisParams: MarketplaceParameter[] = [{ name: 'REDIS_MAXMEMORY', type: 'string', default: '256mb', description: 'Bellek sınırı (ör. 256mb).' }]
const tokenParams: MarketplaceParameter[] = [{ name: 'API_TOKEN', type: 'secret', description: 'Servisin erişim anahtarı; kurulumu onaylarken sen girersin.' }, { name: 'REGION', type: 'choice', choices: ['eu', 'us'], default: 'eu', description: 'Bölge.' }]

function pkg(name: string, title: string, description: string, tags: string[], icon: string, parameters: MarketplaceParameter[], type: 'app' | 'catalog' | 'mcp', extra: Partial<MarketplaceDetail> = {}): MarketplaceDetail {
  return {
    ...base, name, version: '1.0.0', title, description, publisher: name.split('/')[0], tags, icon, types: [type], digest: `sha256:${name.length.toString(16).padStart(2, '0')}${'ab12cd34'.repeat(7)}${'0'.repeat(6)}`.slice(0, 71),
    capabilities: [{ type, id: name.split('/')[1], installable: true }],
    manifest: {
      name, version: '1.0.0', title, description, parameters,
      requires: type === 'app' ? { docker: true } : undefined,
      permissions: type === 'app' ? { network: ['127.0.0.1'] } : type === 'mcp' ? { exec: ['node'], network: ['issues.example.test'] } : { exec: [] },
      provides: [{ type, id: name.split('/')[1], ...(type === 'app' ? { compose: 'compose.yaml', services: [name.split('/')[1] === 'redis' ? 'cache' : name.split('/')[1] === 'mailpit' ? 'mail' : 'db'] } : type === 'mcp' ? { transport: 'stdio' } : { bundle: 'catalog.json' }) }],
    },
    ...extra,
  }
}

const packages: MarketplaceDetail[] = [
  pkg('agentshell/postgres', 'PostgreSQL', 'Yerel geliştirme için PostgreSQL 16. Veriler adlandırılmış bir birimde durur; paketi kaldırınca silinmez.', ['database', 'sql', 'postgres'], 'database', postgresParams, 'app', { publisher: 'AgentShell' }),
  pkg('agentshell/redis', 'Redis', 'Yerel geliştirme için Redis 7. Yalnız yerel makineden erişilir; veriler kalıcı değildir.', ['cache', 'redis', 'queue'], 'cache', redisParams, 'app', { publisher: 'AgentShell' }),
  pkg('agentshell/mailpit', 'Mailpit', 'Yerel e-posta sunucusu ve web arayüzü. Uygulamanın gönderdiği postalar dışarı çıkmaz, arayüzde görünür.', ['mail', 'smtp', 'testing'], 'mail', [], 'app', { publisher: 'AgentShell' }),
  pkg('acme/echo-api', 'Echo API', 'Yerel klasörden gelen örnek servis: erişim anahtarı ister (gizli parametre).', ['api', 'demo'], 'server', tokenParams, 'app', { source: 'local', source_label: 'Yerel', publisher: 'acme' }),
  pkg('acme/takim-araclari', 'Takım araçları', 'Takımın ortak komutlarını katalog olarak ekler.', ['catalog', 'team'], 'terminal', [], 'catalog', { source: 'local', source_label: 'Yerel', publisher: 'acme' }),
  pkg('acme/issue-tracker', 'Issue takibi', 'Takımın issue kayıtlarını arayan ve açıp kapatan MCP bağlayıcısı. Yazan araçlar sen onaylayana kadar bekler.', ['mcp', 'issues', 'demo'], 'issues', [], 'mcp', { source: 'local', source_label: 'Yerel', publisher: 'acme' }),
  pkg('acme/changed', 'Değişen paket', 'Onay anında içeriği değişmiş bir paket (hata gösterimi için).', ['demo'], 'package', [], 'app', { source: 'local', source_label: 'Yerel', publisher: 'acme' }),
  {
    ...base, source: 'local', source_label: 'Yerel', name: 'acme/kirik', version: '', title: 'acme/kirik', types: [], valid: false, installable: false, description: undefined, capabilities: undefined,
    problems: [{ path: 'provides[0].compose', message: 'dosya bulunamadı: compose.yaml' }, { path: 'parameters[1].name', message: 'yinelenen parametre "DB_NAME"' }],
  },
]

// teamPackages bir ekip kayıt defterinin (demo) iki paketidir: biri gizli anahtar ister, öteki istemez (kendiliğinden onay denemesi).
const teamPackages = (registry: string, source: string): MarketplaceDetail[] => {
  const extra = { source, source_label: `Ekip: ${registry}`, publisher: 'hotel' }
  const remote = (item: MarketplaceDetail): MarketplaceDetail => ({ ...item, manifest: item.manifest && { ...item.manifest, provides: item.manifest.provides.map(capability => ({ ...capability, transport: 'http' })) } })
  return [
    pkg('hotel/jira-mcp', 'Jira bağlayıcısı', 'Otel ekibinin Jira bağlayıcısı: kayıt arar ve yorum ekler. Erişim anahtarı ister.', ['mcp', 'jira'], 'issues', [{ name: 'TOKEN', type: 'secret', description: 'Jira erişim anahtarı' }], 'mcp', extra),
    pkg('hotel/aciklama', 'Açıklama aracı', 'Anahtar istemeyen küçük bir ekip bağlayıcısı (uzak MCP).', ['mcp', 'demo'], 'terminal', [], 'mcp', extra),
  ].map(remote)
}

// Doğrulanmamış dış kaynaklar (demo): Docker Hub ham imajları ve MCP Registry sunucuları. Kaynak kapalıyken hiçbir sonuç gelmez; açıkken yalnız sorgu doluyken aranır. Sorguda "hata" sözcüğü
// başarısız kaynağı taklit eder (sabit Türkçe metin).
const dockerHubSource = { source: 'dockerhub', source_label: 'Ham imaj (doğrulanmamış)', verified: false, valid: true, installable: true, problems: [] as { path: string; message: string }[] }
const mcpRegistrySource = { source: 'mcpregistry', source_label: 'Topluluk (doğrulanmamış)', verified: false, valid: true, installable: true, problems: [] as { path: string; message: string }[] }
const dockerParams: MarketplaceParameter[] = [
  { name: 'PORTS', type: 'string', default: '', multiline: true, required: false, description: 'Yayınlanacak portlar, her satıra bir eşleme: <ana makine portu>:<konteyner portu> (ör. 8080:80). Yalnız 127.0.0.1 üzerinden yayınlanır; boş bırakırsan port açılmaz.' },
  { name: 'ENV', type: 'string', default: '', multiline: true, required: false, description: 'Ortam değişkenleri, her satıra bir ANAHTAR=değer (anahtar BÜYÜK_HARF olmalı). Gizli görünen anahtarların (parola, token, anahtar...) değeri gizli saklanır: yalnız örneğin .env dosyasında (0600) durur, ajanlara ve compose dosyasına yazılmaz. Diğerleri gizli DEĞİLDİR.' },
  { name: 'VOLUME_PATH', type: 'string', default: '', required: false, description: 'İsteğe bağlı kalıcı birim: konteyner içindeki bağlama yolu (ör. /data). Ana makine klasörü bağlanamaz; boşsa veri kalıcı olmaz.' },
]
const dockerTags: Record<string, string[]> = { 'dockerhub/library/redis': ['7.4.1-alpine', '7.4.0-alpine', 'latest'], 'dockerhub/bitnami/redis': ['latest'] }
const dockerPackage = (name: string, title: string, description: string, version?: string): MarketplaceDetail => {
  const tags = dockerTags[name]
  const tag = version ?? tags.find(item => item !== 'latest') ?? tags[0]
  return {
    ...dockerHubSource, name, version: tag, title, description, publisher: 'Docker Hub', tags: ['docker-hub', 'ham-imaj'], icon: 'package', types: ['app'], digest: `sha256:${'d0c4e2'.repeat(10)}${tag.length.toString(16).padStart(4, '0')}`.slice(0, 71),
    capabilities: [{ type: 'app', id: 'app', installable: true }], versions: tags, warnings: [UNVERIFIED_TEXT, ...(tag === 'latest' ? ['latest etiketi sabit değil'] : [])],
    manifest: { name, version: tag, title, description, parameters: dockerParams, requires: { docker: true }, permissions: { network: ['127.0.0.1 (yayınlanan portlar)', 'konteyner internete erişebilir'] }, provides: [{ type: 'app', id: 'app', compose: 'compose.yaml', services: ['app'] }] },
  }
}
const mcpRegistryPackages = (): MarketplaceDetail[] => [
  {
    ...mcpRegistrySource, name: 'mcpregistry/io.example.tools/notes-server', version: '1.4.2', title: 'notes-server', description: 'Not alma sunucusu (topluluk MCP sunucusu).', publisher: 'io.example.tools', tags: ['mcp', 'mcp-registry'], icon: 'terminal', types: ['mcp'], digest: `sha256:${'9a8b7c'.repeat(10)}0001`.slice(0, 71),
    capabilities: [{ type: 'mcp', id: 'notes-server', installable: true }], warnings: [UNVERIFIED_TEXT],
    manifest: { name: 'mcpregistry/io.example.tools/notes-server', version: '1.4.2', title: 'notes-server', parameters: [{ name: 'NOTES_API_TOKEN', type: 'secret', description: 'Erişim anahtarı' }], requires: { binaries: ['npx'] }, permissions: { exec: ['npx'] }, provides: [{ type: 'mcp', id: 'notes-server', transport: 'stdio' }] },
  },
  {
    ...mcpRegistrySource, name: 'mcpregistry/io.example.cloud/legacy-server', version: '1.0.0', title: 'legacy-server', description: 'Yalnız SSE sunan eski sunucu.', publisher: 'io.example.cloud', tags: ['mcp', 'mcp-registry'], icon: 'terminal', types: ['mcp'], installable: false,
    capabilities: [{ type: 'mcp', id: 'legacy-server', installable: false, note: 'Desteklenmeyen sunucu türü' }], warnings: [UNVERIFIED_TEXT],
  },
]
const UNVERIFIED_TEXT = 'Doğrulanmamış kaynak: bu paketi AgentShell ya da ekibin denetlemedi. Ne çalışacağını aşağıda kontrol et.'

const services: Record<string, MarketplaceSheet['services']> = {
  'agentshell/postgres': [{ capability: 'postgres', name: 'db', image: 'postgres:16.6-alpine', ports: ['Yalnız bu makineden · port kurulumda atanır → 5432'], volumes: ['Veri birimi pgdata → /var/lib/postgresql/data'] }],
  'agentshell/redis': [{ capability: 'redis', name: 'cache', image: 'redis:7.4.1-alpine', ports: ['Yalnız bu makineden · port kurulumda atanır → 6379'], volumes: [] }],
  'agentshell/mailpit': [{ capability: 'mailpit', name: 'mail', image: 'axllent/mailpit:v1.21.8', ports: ['Yalnız bu makineden · port kurulumda atanır → 1025', 'Yalnız bu makineden · port kurulumda atanır → 8025'], volumes: [] }],
  'acme/echo-api': [{ capability: 'echo-api', name: 'web', image: 'nginx:1.27.0', ports: ['Yalnız bu makineden · port kurulumda atanır → 8080'], volumes: [] }],
  'acme/changed': [{ capability: 'changed', name: 'web', image: 'nginx:1.27.0', ports: ['Yalnız bu makineden · port kurulumda atanır → 8080'], volumes: [] }],
}

const objectsFor = (short: string, name: string): MarketplaceObject[] => {
  const title = name.split('/')[1]
  if (name === 'acme/issue-tracker') return []
  if (name === 'acme/takim-araclari') return [{ kind: 'collection', id: `col_${short}`, name: `Takım araçları · ${short}` }, { kind: 'command', id: `cmd_${short}`, name: 'Temizle' }]
  return [{ kind: 'launcher', id: `cmd_${short}`, name: `${title} · ${short}` }]
}

const connectionFor = (name: string, ports: Record<string, number>, secrets: Record<string, string>, masked: boolean): MarketplaceOutput[] => {
  const secret = (key: string) => masked ? '•••' : secrets[key] ?? ''
  const port = (key: string) => String(ports[key] ?? 0)
  switch (name) {
    case 'agentshell/postgres': return [
      { name: 'DATABASE_URL', value: `postgres://app:${secret('DB_PASSWORD')}@127.0.0.1:${port('db:5432')}/app`, secret: true },
      { name: 'PGHOST', value: '127.0.0.1' }, { name: 'PGPORT', value: port('db:5432') },
    ]
    case 'agentshell/redis': return [{ name: 'REDIS_URL', value: `redis://127.0.0.1:${port('cache:6379')}/0` }, { name: 'REDIS_HOST', value: '127.0.0.1' }, { name: 'REDIS_PORT', value: port('cache:6379') }]
    case 'agentshell/mailpit': return [{ name: 'SMTP_HOST', value: '127.0.0.1' }, { name: 'SMTP_PORT', value: port('mail:1025') }, { name: 'MAILPIT_URL', value: `http://127.0.0.1:${port('mail:8025')}` }]
    case 'acme/echo-api': return [{ name: 'API_TOKEN', value: secret('API_TOKEN'), secret: true }, { name: 'ECHO_PORT', value: port('web:8080') }]
    default: return name.startsWith('dockerhub/') ? Object.entries(ports).map(([key, value]) => ({ name: `PORT_${key.split(':')[1]}`, value: String(value) })) : []
  }
}

// Gizli görünen ENV anahtarları (M2.3 kuralının sadeleştirilmiş hâli): değerleri genel parametrelerde saklanmaz, yalnız bu sınıftaki gizli değerlerde durur.
const sensitiveEnvKey = (key: string) => /(PASSWORD|PASSWD|SECRET|TOKEN|API_?KEY|PRIVATE_?KEY|CREDENTIAL)S?$/.test(key.toUpperCase())
const splitEnv = (text: string) => {
  const secrets: Record<string, string> = {}
  const lines = text.split(/\r?\n/).map(line => line.trim()).filter(Boolean).map(line => {
    const [key, ...rest] = line.split('=')
    if (sensitiveEnvKey(key) && rest.join('=') !== '') { secrets[`ENV_${key}`] = rest.join('='); return `${key}=` }
    return line
  })
  return { text: lines.join('\n'), secrets }
}

type DemoInstance = MarketplaceInstance & { _secrets: Record<string, string>; _removeAfter?: boolean; _manifest?: MarketplaceManifest }

export class DemoMarketplace {
  private installs: MarketplaceInstall[]
  private instances: DemoInstance[] = []
  private nextPort = 32768
  private counter = 0
  // Güncelleme demosu: acme/echo-api 1.0.0 kurulduysa kaynakta 1.1.0 vardır. updateGen kaynağın "yeniden değişmesini" taklit eder (eski özetle uygulama 409 verir).
  private updateGen = 1

  // seedAgentInstall doluysa o paket için bir ajanın açtığı bekleyen istek (pi_demo_agent) hazır gelir: Agents sayfasında "senden bekleyen" olarak görünür.
  // Demo kipi adresteki ?agent_install=<paket> ile verir (varsayılan demo Agents sayısını değiştirmez).
  // connectors demo MCP bağlayıcılarıdır (kurulu mcp örneklerinin araçları, çağrı kaydı, yazma onayları).
  readonly connectors: DemoConnectors
  // Ekip kayıt defterleri (git): demoda çekme sahtedir; adresteki "bozuk" sözcüğü hatalı çekmeyi taklit eder.
  private registries: MarketplaceRegistry[] = []
  // Doğrulanmamış kaynak anahtarları (varsayılan kapalı) ve yazılan yerel tarifler.
  private externalOn: Record<string, boolean> = { dockerhub: false, mcpregistry: false }
  private recipes: MarketplaceDetail[] = []
  constructor(private emit: (event?: string) => void, seedAgentInstall = '') {
    this.connectors = new DemoConnectors(event => this.emit(event))
    this.installs = []
    const seeded = seedAgentInstall ? packages.find(item => item.name === seedAgentInstall && item.valid) : undefined
    if (seeded) this.installs.push({ id: 'pi_demo_agent', name: seeded.name, version: seeded.version, source: seeded.source, digest: seeded.digest ?? '', params: seeded.name === 'agentshell/postgres' ? { DB_NAME: 'orders' } : undefined, requested_by: 'ajan:Claude Code', status: 'pending', created_at: new Date(Date.now() - 4 * 60_000).toISOString() })
  }

  // installHook demo kancasını verilen pencereye kurar: panelin kendi arayüzü olmayan ajan çağrısını tarayıcıdan taklit eder (Playwright ve elle deneme). Yalnız demo API seçildiğinde çağrılır;
  // gerçek sunucuya bağlı panelde kanca bulunmaz.
  installHook(target: object) {
    (target as { __agentshellDemo?: unknown }).__agentshellDemo = { callConnector: (tool: string, args?: Record<string, unknown>, caller?: string) => this.connectors.call(tool, args, caller), disableConnector: (alias: string) => this.connectors.disable(alias), moveUpdateSource: () => this.moveUpdateSource() }
  }

  // all yerleşik, yerel ve (çekilmiş) ekip kayıt defteri paketlerinin hepsidir.
  private all(): MarketplaceDetail[] {
    return [...packages, ...this.recipes, ...this.registries.filter(reg => reg.name).flatMap(reg => teamPackages(reg.name, reg.source))]
  }

  // externalAll açık doğrulanmamış kaynakların paketleridir (sıra: mcpregistry, dockerhub).
  private externalAll(): MarketplaceDetail[] {
    return [
      ...(this.externalOn.mcpregistry ? mcpRegistryPackages() : []),
      ...(this.externalOn.dockerhub ? [dockerPackage('dockerhub/library/redis', 'redis', 'Redis, dünyanın en hızlı bellek içi veri platformu (Docker resmi imajı).'), dockerPackage('dockerhub/bitnami/redis', 'bitnami/redis', 'Bitnami Redis imajı.')] : []),
    ]
  }

  private find(source: string, name: string, version?: string) {
    if (source === 'dockerhub' || source === 'mcpregistry') {
      if (!this.externalOn[source]) throw demoError('bu kaynak kapalı: Kaynaklar sayfasından aç', 409)
      const found = this.externalAll().find(item => item.name === name && item.source === source)
      if (!found) throw demoError(`paket bulunamadı: ${name}`, 404)
      if (source === 'dockerhub' && version) {
        if (!dockerTags[name]?.includes(version)) throw demoError(`paket bulunamadı: ${name}`, 404)
        return dockerPackage(name, found.title, found.description ?? '', version)
      }
      return found
    }
    const found = this.all().find(item => item.name === name && (!source || item.source === source) && (!version || item.version === version))
    if (!found) throw demoError(`paket bulunamadı: ${name}`, 404)
    return found
  }

  async search(query = '', type = '', source = ''): Promise<MarketplaceSearch> {
    const q = query.trim().toLowerCase()
    const matches = this.all().filter(item => (!source || item.source === source) && (!type || item.types?.includes(type)) && (!q || `${item.name} ${item.title} ${item.description ?? ''} ${(item.tags ?? []).join(' ')}`.toLowerCase().includes(q)))
    // Doğrulanmamış kaynaklar yalnız açıksa ve sorgu doluysa aranır; "hata" sözcüğü başarısız kaynağı taklit eder (sabit metin, arama bozulmaz).
    const external: MarketplaceDetail[] = []
    const unverifiedErrors: { source: string; message: string }[] = []
    if (q && (!source || source === 'dockerhub' || source === 'mcpregistry')) {
      for (const id of ['mcpregistry', 'dockerhub']) {
        if (!this.externalOn[id] || (source && source !== id) || (type && ((id === 'dockerhub' && type !== 'app') || (id === 'mcpregistry' && type !== 'mcp')))) continue
        if (q.includes('hata')) { unverifiedErrors.push({ source: id, message: id === 'dockerhub' ? "Docker Hub'a ulaşılamadı; ham imaj sonuçları eksik olabilir" : "MCP Registry'ye ulaşılamadı; topluluk sonuçları eksik olabilir" }); continue }
        external.push(...this.externalAll().filter(item => item.source === id && (id !== 'dockerhub' || q.split(/\s+/).every(word => item.name.includes(word) || (item.description ?? '').toLowerCase().includes(word))) && (id !== 'mcpregistry' || q.split(/\s+/).every(word => `${item.name} ${item.description ?? ''}`.toLowerCase().includes(word)))))
      }
    }
    const verifiedOnly = source === 'dockerhub' || source === 'mcpregistry' ? [] : matches
    return { packages: structuredClone([...verifiedOnly, ...external].map(({ manifest: _manifest, versions: _versions, warnings: _warnings, ...rest }) => rest)), warnings: [], unverified_errors: unverifiedErrors }
  }
  async describe(source: string, name: string, version?: string): Promise<MarketplaceDetail> { return structuredClone(this.find(source, name, version)) }
  async sheet(source: string, name: string, version?: string, params?: Record<string, string>): Promise<MarketplaceSheet> {
    const found = this.find(source, name, version)
    if (source === 'dockerhub' || source === 'mcpregistry') return this.externalSheet(found, params ?? {})
    return {
      requirements: found.manifest?.requires?.docker ? [{ label: 'Docker', met: true }] : [],
      services: structuredClone(services[name] ?? []),
      connectors: name === 'acme/issue-tracker' ? [{ capability: 'issues', transport: 'stdio', command: 'node', args: ['server.js'], env_names: [], allow: ['search_issues', 'get_issue', 'create_issue', 'close_issue'], writes: ['create_issue', 'close_issue'], expose: 'on_demand' }] : undefined,
      commands: name === 'acme/takim-araclari' ? [{ capability: 'takim-araclari', name: 'Temizle', command: 'rm -rf build dist' }, { capability: 'takim-araclari', name: 'Lint', command: 'npm run lint' }] : [],
    }
  }
  // externalSheet doğrulanmamış bir paketin kurulum özetidir: sabit uyarı, (varsa) latest uyarısı ve ham imajın özete sabitlenmiş compose özeti.
  private externalSheet(found: MarketplaceDetail, params: Record<string, string>): MarketplaceSheet {
    const sheet: MarketplaceSheet = { requirements: [], services: [], commands: [], connectors: [], unverified: true, warnings: [...(found.warnings ?? [])], versions: found.versions ?? [], version: found.version }
    if (found.source === 'dockerhub') {
      const ns = found.name.replace('dockerhub/', '')
      const ports = (params.PORTS ?? '').split(/[\n,]/).map(line => line.trim()).filter(Boolean)
      const bad = ports.find(port => !/^(127\.0\.0\.1:)?\d+:\d+(\/(tcp|udp))?$/.test(port))
      if (bad) sheet.warnings = [...(sheet.warnings ?? []), `PORTS ${bad}: yalnız 127.0.0.1 üzerinden <ana makine portu>:<konteyner portu> biçimi kabul edilir`]
      const secretKeys = (params.ENV ?? '').split(/\r?\n/).map(line => line.split('=')[0].trim()).filter(key => key && sensitiveEnvKey(key))
      if (secretKeys.length > 0) sheet.warnings = [...(sheet.warnings ?? []), `ENV içinde gizli görünen anahtar var (${secretKeys.join(', ')}): değeri gizli saklanır (yalnız örneğin .env dosyasında), ajanlara ve compose dosyasına yazılmaz.`]
      sheet.requirements = [{ label: 'Docker', met: true }]
      sheet.services = [{ capability: 'app', name: 'app', image: `${ns}@sha256:${'d0c4e2'.repeat(10)}${found.version.length.toString(16).padStart(4, '0')}`.slice(0, 80), ports: bad ? [] : ports.map(port => `Yalnız bu makineden · ${port.replace('127.0.0.1:', '')}`), volumes: params.VOLUME_PATH ? [`Veri birimi data → ${params.VOLUME_PATH}`] : [] }]
    } else if (found.installable) {
      sheet.requirements = [{ label: 'npx (komut)', met: true }]
      sheet.connectors = [{ capability: 'notes-server', transport: 'stdio', command: 'npx', args: ['-y', '@example/notes-mcp@1.4.2'], env_names: ['NOTES_API_TOKEN'], allow: ['*'], writes: ['*'], expose: 'on_demand' }]
    }
    return sheet
  }
  async setExternal(source: string, enabled: boolean): Promise<MarketplaceExternalSource[]> {
    if (source !== 'dockerhub' && source !== 'mcpregistry') throw demoError('yalnız dockerhub ve mcpregistry açılıp kapatılır', 404)
    this.externalOn[source] = enabled
    this.emit()
    return this.externalStates()
  }
  private externalStates(): MarketplaceExternalSource[] {
    return [
      { id: 'dockerhub', label: 'Ham imaj (doğrulanmamış)', enabled: this.externalOn.dockerhub, toggle_label: "Docker Hub'da ara", description: "Küratörlü tarif yoksa Docker Hub'daki ham imajları arar ve bir uygulama paketine çevirir. Arama metni Docker Hub'a gönderilir." },
      { id: 'mcpregistry', label: 'Topluluk (doğrulanmamış)', enabled: this.externalOn.mcpregistry, toggle_label: "MCP Registry'de ara", description: "Herkese açık MCP Registry'deki topluluk MCP sunucularını arar. Arama metni MCP Registry'ye gönderilir." },
    ]
  }
  // recipe hazır bir ham imaj örneğini yerel bir tarife çevirir (demo): yalnız dockerhub ve hazır örnek; var olan ad hata; hiçbir şey kurulmaz.
  // instanceManifest örneğin kendi (kurulumda saklanan) bildirimidir: kaynak kapalıyken de çalışır.
  async instanceManifest(id: string): Promise<MarketplaceManifest> {
    const found = this.instances.find(item => item.id === id || item.short_id === id)
    if (!found) throw demoError('kurulu paket bulunamadı', 404)
    const manifest = found._manifest ?? this.find(found.source, found.name).manifest
    if (!manifest) throw demoError('örneğin bildirimi okunamadı', 404)
    return structuredClone(manifest)
  }
  async recipe(id: string, name: string): Promise<MarketplaceRecipeResult> {
    const found = this.instances.find(item => item.id === id || item.short_id === id)
    if (!found) throw demoError('kurulu paket bulunamadı', 404)
    if (found.source !== 'dockerhub' || found.status !== 'ready') throw demoError('yalnız hazır durumdaki bir ham imaj (Docker Hub) örneği tarife çevrilebilir', 409)
    if (!/^[a-z0-9][a-z0-9-]*\/[a-z0-9][a-z0-9-]*$/.test(name) || name.startsWith('agentshell/')) throw demoError('ad <yayıncı>/<ad> biçiminde olmalı (küçük harf, rakam ve tire)', 400)
    if (this.all().some(item => item.name === name)) throw demoError('bu adla bir paket zaten var: başka bir ad seç (var olan tarifin üzerine yazılmaz)', 409)
    this.recipes.push(pkg(name, name.split('/')[1], `Ham imajdan türetilmiş tarif: ${found.name}`, ['docker-hub', 'tarif'], 'package', [], 'app', { source: 'local', source_label: 'Yerel', publisher: name.split('/')[0] }))
    this.emit()
    return { name, version: '1.0.0', source: 'local', message: 'Tarif Yerel kaynağa yazıldı; kurmak için kullanıcı onayı gerekir.' }
  }
  // Eklenen yerel klasörler (demo): sunucudaki kuralların sadeleştirilmiş hâli (kök dizin, ev klasörü, göreli yol reddedilir).
  private addedLocal: string[] = []
  private localRoots(): MarketplaceLocalRoots { return { roots: ['/Users/demo/.agentshell/packages', ...this.addedLocal], added_roots: [...this.addedLocal] } }
  async addLocalSource(path: string): Promise<MarketplaceLocalRoots> {
    const clean = path.trim().replace(/\/+$/, '') || '/'
    if (!clean.startsWith('/')) throw demoError('Klasör yolu mutlak olmalı (örn. /Users/ad/paketler)', 400)
    if (clean === '/') throw demoError("Kök dizin ('/') yerel kaynak olamaz", 400)
    if (clean === '/Users/demo') throw demoError('Ev klasörünün kendisi yerel kaynak olamaz; paketlerin durduğu bir alt klasör ekle', 400)
    if (clean === '/Users/demo/.agentshell/packages' || this.addedLocal.includes(clean)) throw demoError('Bu klasör zaten bir yerel kaynak', 409)
    this.addedLocal.push(clean)
    this.emit()
    return this.localRoots()
  }
  async removeLocalSource(path: string): Promise<MarketplaceLocalRoots> {
    const clean = path.trim().replace(/\/+$/, '')
    if (!this.addedLocal.includes(clean)) throw demoError('Bu klasör eklenen yerel kaynaklar arasında yok', 404)
    this.addedLocal = this.addedLocal.filter(item => item !== clean)
    this.emit()
    return this.localRoots()
  }
  async sources(): Promise<MarketplaceSources> {
    const teams = this.registries.filter(reg => reg.name).map(reg => ({ id: reg.source, label: `Ekip: ${reg.name}`, verified: true, description: `Ekip kayıt defteri (git): ${reg.url}`, package_count: reg.package_count, roots: [] as string[] }))
    return { sources: [
      { id: 'builtin', label: 'Yerleşik', verified: true, description: 'AgentShell ile birlikte gelen tarifler.', package_count: packages.filter(item => item.source === 'builtin').length, roots: [] },
      { id: 'local', label: 'Yerel', verified: true, description: 'Bu makinedeki klasörlerden okunan paketler.', package_count: packages.filter(item => item.source === 'local').length, roots: this.localRoots().roots, added_roots: [...this.addedLocal] },
      ...teams,
    ], registries: structuredClone(this.registries), warnings: this.registries.filter(reg => reg.status === 'error').map(reg => `Ekip kayıt defteri ${reg.name || reg.url} çekilemedi (son iyi önbellek kullanılıyor): ${reg.error}`), external: this.externalStates() }
  }

  // Ekip kayıt defterleri (demo): sunucudaki adres kurallarının sadeleştirilmiş hâli.
  private checkRegistryURL(raw: string): string {
    const url = raw.trim()
    const reject = (why: string) => { throw demoError(`geçersiz git adresi: ${why}`, 400) }
    if (!url) reject('adres boş')
    if (url.startsWith('-')) reject('adres "-" ile başlayamaz (seçenek gibi görünüyor)')
    if (/[\s\x00-\x1f]/.test(url) || url.includes('::')) reject('adres boşluk, denetim karakteri ya da "::" içeremez')
    const https = /^https:\/\/[A-Za-z0-9.-]+(:\d+)?\/[^\s?#]+$/.test(url)
    const ssh = /^ssh:\/\/([A-Za-z0-9_][A-Za-z0-9._-]*@)?[A-Za-z0-9.-]+(:\d+)?\/[^\s?#]+$/.test(url)
    const scp = /^[A-Za-z0-9_][A-Za-z0-9._-]*@[A-Za-z0-9][A-Za-z0-9.-]*:[^\s-][^\s]*$/.test(url)
    if (!https && !ssh && !scp) reject('yalnız https://, ssh:// ya da kullanıcı@ana-makine:yol biçimleri kabul edilir (yerel yol ve file:// kabul edilmez)')
    return url
  }
  private checkRegistryRef(raw = ''): string {
    const ref = raw.trim()
    if (ref && (!/^[A-Za-z0-9_][A-Za-z0-9._/+-]*$/.test(ref) || ref.includes('..'))) throw demoError('geçersiz ref', 400)
    return ref
  }
  async registryPreview(input: MarketplaceRegistryInput): Promise<{ command: string }> {
    const url = this.checkRegistryURL(input.url)
    const ref = this.checkRegistryRef(input.ref)
    return { command: `git -c protocol.file.allow=never -c core.hooksPath=/dev/null -c core.sshCommand=ssh -o BatchMode=yes -c submodule.recurse=false clone --depth 1 --no-tags --single-branch --no-recurse-submodules${ref ? ` --branch=${ref}` : ''} -- ${url} <önbellek>` }
  }
  async registryAdd(input: MarketplaceRegistryInput): Promise<MarketplaceRegistry> {
    const url = this.checkRegistryURL(input.url)
    const ref = this.checkRegistryRef(input.ref)
    if (input.auth && input.auth !== 'system') throw demoError('kimlik doğrulama kipi yalnız "system" olabilir', 400)
    if (this.registries.some(reg => reg.url === url && reg.ref === ref)) throw demoError('bu adres ve ref ile bir ekip kayıt defteri zaten ekli', 409)
    const broken = url.includes('bozuk')
    const slug = (url.split(/[/:]/).pop() ?? 'ekip').replace(/\.git$/, '').replace(/-registry$/, '').toLowerCase().replace(/[^a-z0-9-]/g, '-').replace(/^[^a-z]+/, '')
    const name = broken ? '' : (slug.length >= 2 ? slug.slice(0, 41) : 'ekip')
    const now = new Date().toISOString()
    const id = `tr_demo_${++this.counter}`
    const reg: MarketplaceRegistry = {
      id, name, url, ref, auth: 'system', auto_approve: false, status: broken ? 'error' : 'ok', error: broken ? "git çekilemedi: Repository not found. | Please make sure you have the correct access rights | and the repository exists." : undefined,
      last_fetch_at: broken ? undefined : now, last_attempt_at: now, package_count: broken ? 0 : 2, created_at: now, source: name ? `team:${id}` : '',
    }
    this.registries.push(reg)
    this.emit()
    return structuredClone(reg)
  }
  async registryRefresh(id: string): Promise<MarketplaceRegistry> {
    const reg = this.registries.find(item => item.id === id)
    if (!reg) throw demoError('ekip kayıt defteri bulunamadı', 404)
    const now = new Date().toISOString()
    reg.last_attempt_at = now
    if (reg.url.includes('bozuk')) { reg.status = 'error'; reg.error = 'git çekilemedi: Repository not found.' } else { reg.status = 'ok'; reg.error = undefined; reg.last_fetch_at = now }
    this.emit()
    return structuredClone(reg)
  }
  async registryRemove(id: string): Promise<void> {
    const index = this.registries.findIndex(item => item.id === id)
    if (index < 0) throw demoError('ekip kayıt defteri bulunamadı', 404)
    this.registries.splice(index, 1)
    this.emit()
  }
  async registryAutoApprove(id: string, on: boolean): Promise<MarketplaceRegistry> {
    const reg = this.registries.find(item => item.id === id)
    if (!reg) throw demoError('ekip kayıt defteri bulunamadı', 404)
    reg.auto_approve = on
    this.emit()
    return structuredClone(reg)
  }
  // sourceRemoved kaynağı kaldırılmış bir ekip kayıt defterine ait örnekler için true verir.
  private sourceRemoved(source: string) { return source.startsWith('team:') && !this.registries.some(reg => reg.source === source) }

  async requestInstall(input: MarketplaceRequestInput): Promise<MarketplaceInstall> {
    const found = this.find(input.source ?? '', input.name, input.version)
    if (!found.valid) throw demoError('paket geçersiz', 422, { problems: found.problems })
    if (!found.installable) throw demoError(`paket kurulamaz: ${found.capabilities?.find(item => !item.installable)?.note ?? 'kurulabilir yetenek yok'}`, 422)
    const secretNames = new Set((found.manifest?.parameters ?? []).filter(param => param.type === 'secret').map(param => param.name))
    for (const key of Object.keys(input.params ?? {})) {
      if (secretNames.has(key)) throw demoError(`gizli parametre bu yolla verilmez: ${key} (gizli değer yalnız panelde girilir; istekte gönderme)`, 400)
    }
    // Gizli görünen ENV anahtarının DEĞERİ istekle gönderilemez (ajan yolu); onayda panelden girilir.
    if (found.source === 'dockerhub' && splitEnv(input.params?.ENV ?? '').text !== (input.params?.ENV ?? '').split(/\r?\n/).map(line => line.trim()).filter(Boolean).join('\n')) throw demoError('gizli parametre bu yolla verilmez: ENV (gizli görünen anahtarın değeri yalnız panelde girilir; istekte gönderme)', 400)
    const created: MarketplaceInstall = { id: `pi_demo_${++this.counter}`, name: found.name, version: found.version, source: found.source, digest: found.digest ?? '', params: input.params, requested_by: 'panel', status: 'pending', created_at: new Date().toISOString() }
    this.installs.unshift(created)
    this.emit()
    // Kendiliğinden onay yalnız yerel süreç başlatmayan ve imaj çekmeyen (katalog, uzak MCP) paketler içindir; ajan parametre verdiyse ya da gizli değer gerekiyorsa panelden onay beklenir.
    const registry = this.registries.find(reg => reg.source === found.source)
    const params = found.manifest?.parameters ?? []
    const needsInput = params.some(param => (param.type === 'secret' ? !param.generate : param.default === undefined && param.required !== false))
    const localOrImage = (found.manifest?.provides ?? []).some(capability => !(capability.type === 'catalog' || (capability.type === 'mcp' && capability.transport === 'http')))
    if (registry?.auto_approve && !needsInput && !localOrImage && Object.keys(input.params ?? {}).length === 0) {
      await this.approve(created.id, {}, `auto:${registry.id}`)
      return structuredClone(this.installs.find(item => item.id === created.id) ?? created)
    }
    return structuredClone(created)
  }
  async listInstalls(status?: string) { return structuredClone(this.installs.filter(item => !status || item.status === status)) }
  async getInstall(id: string): Promise<MarketplaceInstall> {
    const found = this.installs.find(item => item.id === id)
    if (!found) throw demoError('kurulum isteği bulunamadı', 404)
    return structuredClone(found)
  }

  async approve(id: string, input: MarketplaceApproveInput, decidedBy = 'panel'): Promise<MarketplaceInstance> {
    const install = this.installs.find(item => item.id === id)
    if (!install) throw demoError('kurulum isteği bulunamadı', 404)
    if (install.status !== 'pending') throw demoError('bu kurulum isteği artık beklemiyor', 409)
    if (install.name === 'acme/changed') {
      install.status = 'failed'
      install.reason = 'paket değişti, yeniden incele'
      this.emit()
      throw demoError('paket değişti, yeniden incele', 409)
    }
    const found = this.find(install.source, install.name, install.version)
    const parameters = found.manifest?.parameters ?? []
    const missing = parameters.filter(param => param.type === 'secret' && !param.generate && !(input.secrets?.[param.name]?.trim())).map(param => param.name)
    if (missing.length) throw demoError(`zorunlu parametre eksik: ${missing.join(', ')}`, 422, { missing })
    const secrets: Record<string, string> = {}
    for (const param of parameters) {
      if (param.type !== 'secret') continue
      secrets[param.name] = input.secrets?.[param.name]?.trim() || Array.from({ length: param.length ?? 24 }, () => 'abcdefghijkmnpqrstuvwxyz23456789'[Math.floor(Math.random() * 32)]).join('')
    }
    const params: Record<string, string> = {}
    for (const param of parameters) if (param.type !== 'secret') params[param.name] = String(input.params?.[param.name] ?? install.params?.[param.name] ?? param.default ?? '')
    // Gizli görünen ENV değerleri genel parametreden ayrılır (yalnız `ANAHTAR=` işaretçisi kalır) ve gizli saklanır.
    if (found.source === 'dockerhub' && params.ENV) {
      const split = splitEnv(params.ENV)
      params.ENV = split.text
      Object.assign(secrets, split.secrets)
    }
    const short = Math.random().toString(16).slice(2, 8).padEnd(6, '0')
    const now = new Date().toISOString()
    const instance: DemoInstance = {
      id: `pk_demo_${++this.counter}`, short_id: short, name: found.name, version: found.version, source: found.source, digest: found.digest ?? '', params,
      secret_names: Object.keys(secrets), status: 'installing', created_at: now, updated_at: now, connection: [], _secrets: secrets, _manifest: structuredClone(found.manifest),
    }
    this.instances.unshift(instance)
    install.status = 'approved'
    install.instance_id = instance.id
    install.decided_at = now
    install.decided_by = decidedBy
    this.emit()
    setTimeout(() => this.finish(instance.id), 900)
    return this.view(instance)
  }

  private finish(id: string) {
    const instance = this.instances.find(item => item.id === id)
    if (!instance || instance.status !== 'installing') return
    // Konteyner portları tariflere göre sabit; ana makine portları rastgele atanmış gibi sıralı verilir.
    const fixed: Record<string, Record<string, number>> = { 'agentshell/postgres': { 'db:5432': this.nextPort++ }, 'agentshell/redis': { 'cache:6379': this.nextPort++ }, 'agentshell/mailpit': { 'mail:1025': this.nextPort++, 'mail:8025': this.nextPort++ }, 'acme/echo-api': { 'web:8080': this.nextPort++ } }
    instance.ports = fixed[instance.name] ?? (instance.source === 'dockerhub' ? this.dockerPorts(instance) : {})
    instance.status = 'ready'
    instance.updated_at = new Date().toISOString()
    if (instance.name === 'acme/issue-tracker') this.connectors.attach(this.view(instance), 'issues')
    this.emit()
  }

  // dockerPorts ham imaj örneğinin PORTS parametresinden "app:<konteyner portu>" -> ana makine portu haritasını üretir.
  private dockerPorts(instance: DemoInstance): Record<string, number> {
    const out: Record<string, number> = {}
    for (const line of (instance.params?.PORTS ?? '').split(/[\n,]/).map(item => item.trim()).filter(Boolean)) {
      const parts = line.replace('127.0.0.1:', '').split('/')[0].split(':')
      if (parts.length === 2) out[`app:${parts[1]}`] = Number(parts[0])
    }
    return out
  }

  private view(instance: DemoInstance): MarketplaceInstance {
    const { _secrets, _removeAfter, _manifest, ...rest } = instance
    void _removeAfter
    void _manifest
    return structuredClone({ ...rest, ...(this.sourceRemoved(instance.source) ? { source_removed: true } : {}), ...(this.updateOf(instance) ? { update_available: this.updateOf(instance) } : {}), connection: instance.status === 'ready' ? connectionFor(instance.name, instance.ports ?? {}, _secrets, true) : [] })
  }
  // --- Güncelleme (demo) ---
  private updateDigest() { return `sha256:${'c0ffee'.repeat(10)}${String(this.updateGen).padStart(4, '0')}` }
  private updateOf(instance: MarketplaceInstance) {
    if (instance.name !== 'acme/echo-api' || instance.version !== '1.0.0') return undefined
    return { version: '1.1.0', digest: this.updateDigest(), same_version: false }
  }
  // moveUpdateSource kaynağın kullanıcı farka bakarken değişmesini taklit eder (demo kancası).
  moveUpdateSource() { this.updateGen++; this.emit() }
  async updatePlan(id: string): Promise<MarketplaceUpdatePlan> {
    const found = this.instances.find(item => item.id === id || item.short_id === id)
    if (!found) throw demoError('kurulu paket bulunamadı', 404)
    const update = this.updateOf(found)
    if (!update) throw demoError('bu paket için güncelleme yok', 404)
    const sheet = await this.sheet('local', found.name)
    sheet.services = sheet.services.map(service => ({ ...service, image: 'nginx:1.27.2', ports: [...(service.ports ?? []), 'Ağdaki herkese açık · 8443 → 8443'] }))
    return structuredClone({
      current: { version: found.version, digest: found.digest, source: found.source },
      target: { version: update.version, digest: update.digest, source: 'local', source_label: 'Yerel' },
      same_version: false,
      permissions: {
        escalations: [
          { kind: 'changed', area: 'app', label: 'İmaj · web (echo-api)', old: 'nginx:1.27.0', new: 'nginx:1.27.2', escalation: true, why: 'yeni ya da değişen imaj' },
          { kind: 'added', area: 'app', label: 'Port · web (echo-api)', new: 'Ağdaki herkese açık · 8443 → 8443', escalation: true, why: 'ağdaki herkese açık yeni port' },
          { kind: 'added', area: 'parameter', label: 'BOLGE', new: 'string, zorunlu', escalation: true, why: 'yeni zorunlu parametre' },
        ],
        changes: [
          { kind: 'added', area: 'parameter', label: 'BOLGE', new: 'string, zorunlu', escalation: true, why: 'yeni zorunlu parametre' },
          { kind: 'removed', area: 'parameter', label: 'REGION', old: 'choice, isteğe bağlı, varsayılan eu', escalation: false },
          { kind: 'changed', area: 'app', label: 'İmaj · web (echo-api)', old: 'nginx:1.27.0', new: 'nginx:1.27.2', escalation: true, why: 'yeni ya da değişen imaj' },
          { kind: 'added', area: 'app', label: 'Port · web (echo-api)', new: 'Ağdaki herkese açık · 8443 → 8443', escalation: true, why: 'ağdaki herkese açık yeni port' },
        ],
      },
      manifest_diff: {
        text: '--- agentshell-package.yaml (1.0.0)\n+++ agentshell-package.yaml (1.1.0)\n@@ -1,8 +1,8 @@\n name: acme/echo-api\n-version: 1.0.0\n+version: 1.1.0\n title: Echo API\n parameters:\n   - name: API_TOKEN\n     type: secret\n-  - name: REGION\n-    type: choice\n+  - name: BOLGE\n+    type: string\n',
        truncated: false, changed: true,
      },
      files: { added: ['nginx.conf'], removed: [], changed: ['agentshell-package.yaml', 'compose.yaml'] },
      file_diffs: [{ path: 'compose.yaml', text: '--- compose.yaml (1.0.0)\n+++ compose.yaml (1.1.0)\n@@ -1,6 +1,7 @@\n services:\n   web:\n-    image: nginx:1.27.0\n+    image: nginx:1.27.2\n     ports:\n+      - "8443:8443"\n', truncated: false, changed: true }],
      parameters: [
        { name: 'API_TOKEN', type: 'secret', state: 'kept', note: 'değer korunuyor' },
        { name: 'BOLGE', type: 'string', state: 'new_required', note: 'yeni zorunlu parametre: değer gerekiyor', description: 'Dağıtım bölgesi (hata yazarsan demo başarısız güncellemeyi gösterir).' },
        { name: 'REGION', type: 'choice', state: 'removed', note: 'yeni sürümde yok: düşer' },
      ],
      inputs: [{ name: 'BOLGE', type: 'string', required: true, description: 'Dağıtım bölgesi (hata yazarsan demo başarısız güncellemeyi gösterir).' }],
      sheet,
    })
  }
  async updateApply(id: string, input: MarketplaceUpdateInput): Promise<MarketplaceInstance> {
    const found = this.instances.find(item => item.id === id || item.short_id === id)
    if (!found) throw demoError('kurulu paket bulunamadı', 404)
    const update = this.updateOf(found)
    if (!update) throw demoError('bu paket için güncelleme yok', 409)
    if (input.target_digest !== update.digest) throw demoError('kaynak değişti: gördüğün fark güncel değil, farkı yeniden incele', 409)
    const region = input.params?.BOLGE?.trim()
    if (!region) throw demoError('zorunlu parametre eksik: BOLGE', 422, { missing: ['BOLGE'] })
    const previous = { version: found.version, digest: found.digest }
    found.status = 'installing'
    found.status_reason = 'güncelleniyor'
    found.update_error = undefined
    found.updated_at = new Date().toISOString()
    this.emit()
    setTimeout(() => {
      if (region === 'hata') {
        found.status = 'ready'
        found.status_reason = undefined
        found.update_error = `güncelleme başarısız, önceki sürüme (${previous.version}) dönüldü: imaj çekilemedi: nginx:1.27.2`
      } else {
        found.version = update.version
        found.digest = update.digest
        found.params = { ...(found.params ?? {}), BOLGE: region }
        delete found.params.REGION
        found.history = [...(found.history ?? []), { at: new Date().toISOString(), text: `${previous.version} → ${update.version} güncellendi` }]
        found.status = 'ready'
        found.status_reason = undefined
      }
      found.updated_at = new Date().toISOString()
      this.emit()
    }, 900)
    return this.view(found)
  }
  async listInstances() { return this.instances.map(instance => this.view(instance)) }
  async getInstance(id: string): Promise<MarketplaceInstance> {
    const found = this.instances.find(item => item.id === id || item.short_id === id)
    if (!found) throw demoError('kurulu paket bulunamadı', 404)
    return this.view(found)
  }
  async objects(id: string): Promise<MarketplaceObject[]> {
    const found = this.instances.find(item => item.id === id || item.short_id === id)
    if (!found) throw demoError('kurulu paket bulunamadı', 404)
    return objectsFor(found.short_id, found.name)
  }
  async reveal(id: string) {
    const found = this.instances.find(item => item.id === id || item.short_id === id)
    if (!found) throw demoError('kurulu paket bulunamadı', 404)
    if (found.status !== 'ready') throw demoError(`örnek hazır değil: ${found.status}`, 409)
    return connectionFor(found.name, found.ports ?? {}, found._secrets, false)
  }
  // packageVars verilen örneklerin çıktılarını gerçek değerleriyle verir (yalnız demo gönderimi içindir).
  async packageVars(ids: string[]): Promise<Record<string, string>> {
    const vars: Record<string, string> = {}
    for (const id of ids) {
      const found = this.instances.find(item => item.id === id || item.short_id === id)
      if (found?.status === 'ready') for (const output of connectionFor(found.name, found.ports ?? {}, found._secrets, false)) vars[output.name] = output.value
    }
    return vars
  }
  async reject(id: string, reason?: string): Promise<MarketplaceInstall> {
    const install = this.installs.find(item => item.id === id)
    if (!install) throw demoError('kurulum isteği bulunamadı', 404)
    if (install.status !== 'pending') throw demoError('bu kurulum isteği artık beklemiyor', 409)
    install.status = 'rejected'
    install.reason = reason
    install.decided_by = 'panel'
    install.decided_at = new Date().toISOString()
    this.emit()
    return structuredClone(install)
  }
  async setParameters(id: string, input: MarketplaceApproveInput): Promise<MarketplaceInstance> {
    const found = this.instances.find(item => item.id === id || item.short_id === id)
    if (!found) throw demoError('kurulu paket bulunamadı', 404)
    if (found.source === 'dockerhub') throw demoError('ham imajın parametreleri kurulumdan sonra değiştirilemez; paketi kaldırıp yeniden kur ya da tarife çevir', 400)
    const declared = new Map((this.find(found.source, found.name).manifest?.parameters ?? []).map(param => [param.name, param]))
    for (const key of Object.keys(input.params ?? {})) {
      const param = declared.get(key)
      if (!param) throw demoError(`bilinmeyen parametre: "${key}"`, 400)
      if (param.type === 'secret') throw demoError(`gizli parametre bu yolla verilmez: ${key}`, 400)
      found.params = { ...(found.params ?? {}), [key]: input.params![key] }
    }
    for (const [key, value] of Object.entries(input.secrets ?? {})) if (value.trim()) found._secrets[key] = value
    found.status = 'installing'
    found.updated_at = new Date().toISOString()
    this.emit()
    setTimeout(() => this.finish(found.id), 700)
    return this.view(found)
  }
  async uninstall(id: string, removeVolumes: boolean): Promise<{ kept_volumes: string[]; warning?: string }> {
    const index = this.instances.findIndex(item => item.id === id || item.short_id === id)
    if (index < 0) throw demoError('kurulu paket bulunamadı', 404)
    const [removed] = this.instances.splice(index, 1)
    this.connectors.detach(removed.id)
    this.emit()
    return { kept_volumes: !removeVolumes && removed.name === 'agentshell/postgres' ? [`as-${removed.short_id}_pgdata`] : [] }
  }
}
