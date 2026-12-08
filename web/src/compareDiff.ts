import type { HTTPDiffEntry } from './types'

export type DiffKindFilter = 'all' | HTTPDiffEntry['kind']

// Yoksayılan bir yol kendisini ve altındaki alanları gizler: "meta" yoksayılınca "meta.id" da düşer.
export const isIgnoredPath = (path: string, ignored: ReadonlySet<string>) => {
  for (const item of ignored) {
    if (path === item || path.startsWith(`${item}.`) || path.startsWith(`${item}[`)) return true
  }
  return false
}

export const visibleDiffEntries = (entries: HTTPDiffEntry[], kind: DiffKindFilter, ignored: ReadonlySet<string>) =>
  entries.filter(entry => (kind === 'all' || entry.kind === kind) && !isIgnoredPath(entry.path, ignored))

// Sayaçlar yoksayılan yolları dışarıda bırakır, tür süzgecinden bağımsızdır.
export const diffCounts = (entries: HTTPDiffEntry[], ignored: ReadonlySet<string>) => {
  const counts = { all: 0, added: 0, removed: 0, changed: 0 }
  for (const entry of entries) {
    if (isIgnoredPath(entry.path, ignored)) continue
    counts.all++
    counts[entry.kind]++
  }
  return counts
}

// Kütüphanede varsa local ve prod varsayılan çifttir; yoksa ilk iki ad, tek ad varsa ikinci boş kalır.
export const defaultCompareEnvironments = (names: string[]): [string, string] => {
  const left = names.includes('local') ? 'local' : names[0] ?? ''
  const right = names.includes('prod') ? 'prod' : names.find(name => name !== left) ?? ''
  return [left, right]
}

// GET, HEAD ve OPTIONS dışındaki yöntemler iki ortama da (prod dahil) gideceği için onay ister.
export const isReadOnlyMethod = (method?: string) => ['GET', 'HEAD', 'OPTIONS'].includes((method ?? 'GET').toUpperCase())

// Sunucudaki domain.DiffJSONBodies'in aynası (demo bağdaştırıcısı için): nesneler sıralı anahtarla, diziler
// indeksle karşılaştırılır; yol söz dizimi beklentilerdekiyle aynıdır. Gerçek davranış sunucudadır.
export function diffJSONBodies(left: string, right: string, limit = 500): { entries: HTTPDiffEntry[]; truncated?: boolean } | { error: string } {
  let leftRoot: unknown
  let rightRoot: unknown
  try { leftRoot = JSON.parse(left) as unknown } catch { return { error: 'left body is not JSON' } }
  try { rightRoot = JSON.parse(right) as unknown } catch { return { error: 'right body is not JSON' } }
  const entries: HTTPDiffEntry[] = []
  let truncated = false
  const add = (entry: HTTPDiffEntry) => { if (entries.length >= limit) truncated = true; else entries.push(entry) }
  const isObject = (value: unknown): value is Record<string, unknown> => typeof value === 'object' && value !== null && !Array.isArray(value)
  const walk = (path: string, l: unknown, r: unknown) => {
    if (isObject(l) && isObject(r)) {
      for (const key of [...new Set([...Object.keys(l), ...Object.keys(r)])].sort()) {
        const child = path ? `${path}.${key}` : key
        if (!(key in r)) add({ path: child, kind: 'removed', left: JSON.stringify(l[key]) })
        else if (!(key in l)) add({ path: child, kind: 'added', right: JSON.stringify(r[key]) })
        else walk(child, l[key], r[key])
      }
    } else if (Array.isArray(l) && Array.isArray(r)) {
      for (let index = 0; index < Math.max(l.length, r.length); index++) {
        const child = `${path}[${index}]`
        if (index >= r.length) add({ path: child, kind: 'removed', left: JSON.stringify(l[index]) })
        else if (index >= l.length) add({ path: child, kind: 'added', right: JSON.stringify(r[index]) })
        else walk(child, l[index], r[index])
      }
    } else if (JSON.stringify(l) !== JSON.stringify(r)) {
      add({ path: path || '$', kind: 'changed', left: JSON.stringify(l), right: JSON.stringify(r) })
    }
  }
  walk('', leftRoot, rightRoot)
  return truncated ? { entries, truncated } : { entries }
}

export const hostOfURL =(url: string) => {
  try { return new URL(url).host } catch { return '' }
}
