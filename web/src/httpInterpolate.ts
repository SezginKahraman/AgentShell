export const PLACEHOLDER_RE = /\{\{\s*([^}]+?)\s*\}\}/g

export type TemplatePart =
  | { kind: 'text'; value: string }
  | { kind: 'var'; raw: string; key: string; resolved?: string }

export const splitTemplate = (text: string, vars: Record<string, string> = {}): TemplatePart[] => {
  const parts: TemplatePart[] = []
  const re = new RegExp(PLACEHOLDER_RE.source, 'g')
  let last = 0
  let match: RegExpExecArray | null
  while ((match = re.exec(text))) {
    if (match.index > last) parts.push({ kind: 'text', value: text.slice(last, match.index) })
    const key = match[1].trim()
    const resolved = Object.prototype.hasOwnProperty.call(vars, key) ? vars[key] : undefined
    parts.push({ kind: 'var', raw: match[0], key, resolved })
    last = match.index + match[0].length
  }
  if (last < text.length) parts.push({ kind: 'text', value: text.slice(last) })
  if (!parts.length) parts.push({ kind: 'text', value: text })
  return parts
}

export const REDACTED_SECRET = '***'

export const maskSecretVars = (vars: Record<string, string>, secretKeys?: string[]): Record<string, string> => {
  if (!secretKeys?.length) return vars
  const secrets = new Set(secretKeys)
  const out: Record<string, string> = {}
  for (const [key, value] of Object.entries(vars)) {
    out[key] = secrets.has(key) && value ? REDACTED_SECRET : value
  }
  return out
}

export const interpolateTemplate = (template: string, vars: Record<string, string>): string => {
  const missing: string[] = []
  const seen = new Set<string>()
  const out = template.replace(/\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}/g, (_match, key: string) => {
    if (!(key in vars)) {
      if (!seen.has(key)) {
        seen.add(key)
        missing.push(key)
      }
      return _match
    }
    return vars[key]
  })
  if (missing.length) throw new Error(`unresolved placeholders: ${missing.join(', ')}`)
  // Paket çıktısı işaretçileri ({{AD}} -> {{AD}}) çözülmüş sayılır: önizleme ve curl gerçek değeri değil adı gösterir.
  let rest = out
  for (const [key, value] of Object.entries(vars)) if (value === `{{${key}}}`) rest = rest.split(value).join('')
  if (rest.includes('{{')) throw new Error('invalid placeholder syntax')
  return out
}

// packageEnvMarkers pazar yeri örneklerinin çıktı adlarını işaretçi değişken yapar: değer tarayıcıya hiç gelmez, gönderimde sunucu çözer.
export const packageEnvMarkers = (names: string[]): Record<string, string> => Object.fromEntries(names.map(name => [name, `{{${name}}}`]))

export const isPackageMarker = (key: string, value: string) => value === `{{${key}}}`


export const httpCollectionVars = (library: { names?: string[]; values?: Record<string, Record<string, string>> }, collection: { environment?: string; stack_id?: string }, stack?: { environment?: string; env?: Record<string, Record<string, string>> }): { name: string; vars: Record<string, string> } => {
  const names = library.names ?? ['local']
  const name = stack?.environment || collection.environment || (names.includes('local') ? 'local' : names[0] || 'local')
  const vars: Record<string, string> = {}
  for (const [key, byEnv] of Object.entries(library.values ?? {})) {
    if (byEnv?.[name] !== undefined) vars[key] = byEnv[name]
  }
  if (stack?.env) {
    for (const [key, byEnv] of Object.entries(stack.env)) {
      if (byEnv?.[name] !== undefined) vars[key] = byEnv[name]
    }
  }
  return { name, vars }
}
