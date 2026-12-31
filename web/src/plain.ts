// plain büyük küçük harfi ve Türkçe harfleri eşitler: "odeme" Ödeme'yi, "internal" İnternal'ı bulur.
export const plain = (text: string) => text.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '').replaceAll('ı', 'i')

const LETTER = /[\p{L}\p{N}]/u

// markParts metni aranan kelimelerin geçtiği yerlerden böler. Sunucu gibi kelime başından eşleşir; parçalar birleşince metnin kendisidir.
export function markParts(text: string, query: string): { text: string; hit: boolean }[] {
  // folded sadeleşmiş metindir; spans her harfinin asıl metindeki yerini tutar.
  let folded = '', offset = 0
  const spans: [number, number][] = []
  for (const char of text) {
    const simple = plain(char)
    folded += simple
    for (let at = 0; at < simple.length; at++) spans.push([offset, offset + char.length])
    offset += char.length
  }
  const marked = new Array<boolean>(text.length).fill(false)
  for (const word of plain(query).split(/[^\p{L}\p{N}]+/u).filter(Boolean)) {
    for (let at = folded.indexOf(word); at >= 0; at = folded.indexOf(word, at + 1)) {
      if (at === 0 || !LETTER.test(folded[at - 1])) marked.fill(true, spans[at][0], spans[at + word.length - 1][1])
    }
  }
  const parts: { text: string; hit: boolean }[] = []
  for (let start = 0, at = 1; at <= text.length; at++) {
    if (at === text.length || marked[at] !== marked[start]) { parts.push({ text: text.slice(start, at), hit: marked[start] }); start = at }
  }
  return parts
}
