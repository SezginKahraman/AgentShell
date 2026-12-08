export type DiffOp = { kind: 'same' | 'removed' | 'added'; text: string }

// Yan yana gösterim için hizalanmış satır: değişen bloklarda silinen ve eklenen satırlar aynı satıra eşlenir.
export type SideBySideRow = {
  kind: 'same' | 'removed' | 'added' | 'changed'
  left?: { no: number; text: string }
  right?: { no: number; text: string }
}

// Tablo boyutu bu sınırı aşarsa (çok büyük gövdeler) ortak başı/sonu kırpılmış orta bölüm tümüyle
// silinmiş + eklenmiş sayılır; arayüz donmasın diye LCS tablosu kurulmaz.
const MAX_LCS_CELLS = 4_000_000

// Satır tabanlı LCS farkı. Ortak ön ek ve son ek önce kırpılır, kalan bölümde dinamik programlama yapılır.
export function diffLines(left: string[], right: string[]): DiffOp[] {
  let start = 0
  while (start < left.length && start < right.length && left[start] === right[start]) start++
  let leftEnd = left.length
  let rightEnd = right.length
  while (leftEnd > start && rightEnd > start && left[leftEnd - 1] === right[rightEnd - 1]) { leftEnd--; rightEnd-- }
  const ops: DiffOp[] = left.slice(0, start).map(text => ({ kind: 'same', text }))
  const a = left.slice(start, leftEnd)
  const b = right.slice(start, rightEnd)
  if (a.length * b.length > MAX_LCS_CELLS) {
    a.forEach(text => ops.push({ kind: 'removed', text }))
    b.forEach(text => ops.push({ kind: 'added', text }))
  } else {
    const width = b.length + 1
    // table[i * width + j] = a[i:] ile b[j:] arasındaki en uzun ortak alt dizi uzunluğu.
    const table = new Uint32Array((a.length + 1) * width)
    for (let i = a.length - 1; i >= 0; i--) {
      for (let j = b.length - 1; j >= 0; j--) {
        table[i * width + j] = a[i] === b[j] ? table[(i + 1) * width + j + 1] + 1 : Math.max(table[(i + 1) * width + j], table[i * width + j + 1])
      }
    }
    let i = 0
    let j = 0
    while (i < a.length && j < b.length) {
      if (a[i] === b[j]) { ops.push({ kind: 'same', text: a[i] }); i++; j++ }
      else if (table[(i + 1) * width + j] >= table[i * width + j + 1]) { ops.push({ kind: 'removed', text: a[i] }); i++ }
      else { ops.push({ kind: 'added', text: b[j] }); j++ }
    }
    while (i < a.length) ops.push({ kind: 'removed', text: a[i++] })
    while (j < b.length) ops.push({ kind: 'added', text: b[j++] })
  }
  right.slice(rightEnd).forEach(text => ops.push({ kind: 'same', text }))
  return ops
}

export function sideBySideRows(left: string[], right: string[]): SideBySideRow[] {
  const rows: SideBySideRow[] = []
  let leftNo = 0
  let rightNo = 0
  const ops = diffLines(left, right)
  for (let index = 0; index < ops.length;) {
    if (ops[index].kind === 'same') {
      rows.push({ kind: 'same', left: { no: ++leftNo, text: ops[index].text }, right: { no: ++rightNo, text: ops[index].text } })
      index++
      continue
    }
    const removed: string[] = []
    const added: string[] = []
    while (index < ops.length && ops[index].kind !== 'same') {
      if (ops[index].kind === 'removed') removed.push(ops[index].text)
      else added.push(ops[index].text)
      index++
    }
    for (let row = 0; row < Math.max(removed.length, added.length); row++) {
      const l = row < removed.length ? { no: ++leftNo, text: removed[row] } : undefined
      const r = row < added.length ? { no: ++rightNo, text: added[row] } : undefined
      rows.push({ kind: l && r ? 'changed' : l ? 'removed' : 'added', left: l, right: r })
    }
  }
  return rows
}

const sortKeys = (value: unknown): unknown => {
  if (Array.isArray(value)) return value.map(sortKeys)
  if (value && typeof value === 'object') {
    return Object.fromEntries(Object.entries(value as Record<string, unknown>).sort(([a], [b]) => a < b ? -1 : a > b ? 1 : 0).map(([key, item]) => [key, sortKeys(item)]))
  }
  return value
}

// Gövde JSON ise anahtarları (iç içe de) sıralanmış, 2 boşluk girintili metni döner; JSON değilse null.
export function sortedPrettyJSON(body: string): string | null {
  try { return JSON.stringify(sortKeys(JSON.parse(body) as unknown), null, 2) } catch { return null }
}

export const bodyLines = (text: string) => text === '' ? [] : text.split('\n')
