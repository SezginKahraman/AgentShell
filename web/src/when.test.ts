import { describe, expect, it } from 'vitest'
import { parseWhen } from './when'

// 25 Aralık 2026 cuma 10:30
const now = new Date(2026, 11, 25, 10, 30)
const read = (text: string) => { const found = parseWhen(text, now); return found && `${found.at.toLocaleString('sv-SE').slice(0, 16)} ${found.text}` }

describe('parseWhen', () => {
  it.each([
    ['15:00 ekibe dön', '2026-12-25 15:00 ekibe dön'],
    ["15.30'da ekibe dön", '2026-12-25 15:30 ekibe dön'],
    ['ekibe dön saat 17', '2026-12-25 17:00 ekibe dön'],
    ['saat 9:15 mail at', '2026-12-26 09:15 mail at'], // bugün geçti
    ['yarın 10:00 HOT-5 tag çıktı mı', '2026-12-26 10:00 HOT-5 tag çıktı mı'],
    ['yarın ürün ekibine yaz', '2026-12-26 09:30 ürün ekibine yaz'],
    ['Öbür gün 14:00 toplantı', '2026-12-27 14:00 toplantı'],
    ['pazartesi günü 11:00 raporu gönder', '2026-12-28 11:00 raporu gönder'],
    ['Salı raporu gönder', '2026-12-29 09:30 raporu gönder'],
    ['cuma 09:00 rapor', '2027-01-01 09:00 rapor'],
    ['28 aralık 14:00 canlı kontrol', '2026-12-28 14:00 canlı kontrol'],
    ['3 Ocak yedeği sil', '2027-01-03 09:30 yedeği sil'],
    ['30 dk sonra çaya bak', '2026-12-25 11:00 çaya bak'],
    ['yarım saat sonra çaya bak', '2026-12-25 11:00 çaya bak'],
    ['2 saat sonra çaya bak', '2026-12-25 12:30 çaya bak'],
    ['15:00', '2026-12-25 15:00 '],
  ])('%s', (text, expected) => expect(read(text)).toBe(expected))

  it.each(['ekibe dön', 'v17.0.5 sürümünü kontrol et', 'HOT-1530 maddesine bak', 'pazarlama ekibine yaz', '25:70 olmaz', ''])('%s: no time', text => expect(read(text)).toBeNull())
})
