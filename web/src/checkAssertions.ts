import type { CheckAssertion, CheckAssertionOp } from './types'

export const MAX_ASSERTIONS = 20
export const MAX_ASSERTION_PATH = 256

export const ASSERTION_OPS: { id: CheckAssertionOp; label: string }[] = [
  { id: 'exists', label: 'exists' },
  { id: 'not_empty', label: 'is not empty' },
  { id: 'equals', label: 'equals' },
  { id: 'contains', label: 'contains' },
]

export const assertionNeedsValue = (op: CheckAssertionOp) => op === 'equals' || op === 'contains'

// Sunucu tarafındaki (internal/domain/check_assertions.go) yol söz dizimiyle aynıdır: nokta ve köşeli parantez, joker yok.
type Step = { key: string } | { index: number }

export function parseAssertionPath(path: string): Step[] | null {
  const steps: Step[] = []
  const stop = /[.[\]]/
  const readKey = (from: number) => { let end = from; while (end < path.length && !stop.test(path[end])) end++; return end }
  let i = 0
  while (i < path.length) {
    const char = path[i]
    if (char === '.') {
      const end = readKey(i + 1)
      if (i === 0 || end === i + 1) return null
      steps.push({ key: path.slice(i + 1, end) })
      i = end
    } else if (char === '[') {
      const closing = path.indexOf(']', i)
      if (closing < 0) return null
      const digits = path.slice(i + 1, closing)
      if (!/^(0|[1-9]\d*)$/.test(digits)) return null
      steps.push({ index: Number(digits) })
      i = closing + 1
    } else if (char === ']' || i !== 0) {
      return null
    } else {
      const end = readKey(i)
      steps.push({ key: path.slice(i, end) })
      i = end
    }
  }
  return steps.length ? steps : null
}

export type AssertionResult = { assertion: CheckAssertion; passed: boolean; detail: string }

const isEmptyValue = (value: unknown) => value === null || value === '' || (Array.isArray(value) && value.length === 0) || (typeof value === 'object' && value !== null && !Array.isArray(value) && Object.keys(value).length === 0)
const valueText = (value: unknown) => typeof value === 'string' ? value : JSON.stringify(value)
const describeValue = (value: unknown) => { const text = JSON.stringify(value); return text.length > 120 ? `${text.slice(0, 120)}…` : text }

// Demo bağdaştırıcısı ve önizleme için sunucudaki değerlendirmenin aynası. Sayılar JS'de float'a çevrildiği için
// 1250.50 gibi değerler "1250.5" olarak karşılaştırılır; kesin davranış sunucudadır.
export function evaluateAssertions(body: string, assertions: CheckAssertion[]): AssertionResult[] {
  let root: unknown
  let parseError = ''
  try { root = JSON.parse(body) as unknown } catch { parseError = 'response body is not JSON' }
  return assertions.map(assertion => {
    if (parseError) return { assertion, passed: false, detail: parseError }
    const steps = parseAssertionPath(assertion.path)
    if (!steps) return { assertion, passed: false, detail: `invalid path "${assertion.path}"` }
    let current: unknown = root
    for (const step of steps) {
      if ('index' in step) {
        if (!Array.isArray(current) || step.index >= current.length) return { assertion, passed: false, detail: 'path not found' }
        current = current[step.index]
      } else {
        if (typeof current !== 'object' || current === null || Array.isArray(current) || !Object.prototype.hasOwnProperty.call(current, step.key)) return { assertion, passed: false, detail: 'path not found' }
        current = (current as Record<string, unknown>)[step.key]
      }
    }
    const got = `got ${describeValue(current)}`
    switch (assertion.op) {
      case 'exists': return { assertion, passed: true, detail: '' }
      case 'not_empty': return isEmptyValue(current) ? { assertion, passed: false, detail: got } : { assertion, passed: true, detail: '' }
      case 'equals': return valueText(current) === (assertion.value ?? '') ? { assertion, passed: true, detail: '' } : { assertion, passed: false, detail: got }
      case 'contains': return valueText(current).includes(assertion.value ?? '') ? { assertion, passed: true, detail: '' } : { assertion, passed: false, detail: got }
      default: return { assertion, passed: false, detail: `unknown op ${String(assertion.op)}` }
    }
  })
}

export const assertionLabel = (assertion: CheckAssertion) => `${assertion.path} ${assertion.op}${assertionNeedsValue(assertion.op) ? ` ${assertion.value ?? ''}` : ''}`
export const assertionLine = (result: AssertionResult) => result.passed ? `✓ ${assertionLabel(result.assertion)}` : `✗ ${assertionLabel(result.assertion)}: ${result.detail}`

// Okunabilir tek satır: "hotels[0].final_rate is not empty", "state equals ok".
export const describeAssertion = (assertion: CheckAssertion) => {
  const op = ASSERTION_OPS.find(item => item.id === assertion.op)?.label ?? assertion.op
  return `${assertion.path} ${op}${assertionNeedsValue(assertion.op) ? ` ${assertion.value ?? ''}` : ''}`
}

// Son yanıt bir JSON nesnesiyse üst düzey anahtarları, dizi ise ilk elemanın anahtarlarını önerir.
// Yolda '.', '[' ya da ']' içeren anahtarlar adreslenemez; atlanır. Yanıt yoksa ya da JSON değilse boş döner.
export function suggestAssertionPaths(body: string | undefined, limit = 8): string[] {
  if (!body) return []
  let parsed: unknown
  try { parsed = JSON.parse(body) as unknown } catch { return [] }
  const addressable = (key: string) => key !== '' && !/[.[\]]/.test(key)
  if (Array.isArray(parsed)) {
    const first = parsed[0]
    if (typeof first !== 'object' || first === null || Array.isArray(first)) return parsed.length ? ['[0]'] : []
    return Object.keys(first).filter(addressable).slice(0, limit).map(key => `[0].${key}`)
  }
  if (typeof parsed !== 'object' || parsed === null) return []
  return Object.keys(parsed).filter(addressable).slice(0, limit)
}

// Son yanıtın durumu 2xx/3xx/4xx ise o beklenir; yanıt yoksa ya da sunucu hatasıysa 200.
export const defaultExpectedStatus = (lastStatus?: number) => lastStatus !== undefined && lastStatus >= 200 && lastStatus < 500 ? lastStatus : 200

// Form satırlarını gönderilecek beklentilere çevirir; yolu boş satırlar atılır, geçersizler hata verir.
export function buildAssertions(rows: CheckAssertion[]): CheckAssertion[] {
  const out: CheckAssertion[] = []
  for (const row of rows) {
    const path = row.path.trim()
    if (!path) continue
    if (path.length > MAX_ASSERTION_PATH) throw new Error(`Assertion path "${path.slice(0, 24)}…" is longer than ${MAX_ASSERTION_PATH} characters.`)
    if (!parseAssertionPath(path)) throw new Error(`Assertion path "${path}" is not valid. Use dots and [index], for example hotels[0].final_rate.`)
    if (row.op === 'contains' && !(row.value ?? '')) throw new Error(`Assertion "${path} contains" needs a value.`)
    out.push(assertionNeedsValue(row.op) ? { path, op: row.op, value: row.value ?? '' } : { path, op: row.op })
  }
  if (out.length > MAX_ASSERTIONS) throw new Error(`At most ${MAX_ASSERTIONS} assertions are allowed.`)
  return out
}
