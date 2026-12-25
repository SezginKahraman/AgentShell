import { clock } from './agents'
import { dateKey } from './sprints'

export const dayOf = (key: string) => new Date(`${key}T00:00:00`)
export const shiftDay = (key: string, days: number) => { const day = dayOf(key); day.setDate(day.getDate() + days); return dateKey(day) }
export const longDay = (key: string) => dayOf(key).toLocaleDateString('tr-TR', { day: 'numeric', month: 'long', weekday: 'long' })
export const isToday = (key: string, now: number) => key === dateKey(new Date(now))
export const isTomorrow = (key: string, now: number) => key === shiftDay(dateKey(new Date(now)), 1)

// whenLabel bugünse saati, değilse günüyle saati söyler.
export function whenLabel(at: string, now: number): string {
  const key = dateKey(new Date(at))
  if (isToday(key, now)) return clock(at)
  return `${isTomorrow(key, now) ? 'yarın' : dayOf(key).toLocaleDateString('tr-TR', { day: 'numeric', month: 'short', weekday: 'short' })} ${clock(at)}`
}

// parseWhen "yarın 10:00 ürün ekibine dön" gibi bir cümleden zamanı ve kalan metni çıkarır. Zaman bulunamazsa null döner.

const DAYS = ['pazar', 'pazartesi', 'salı', 'çarşamba', 'perşembe', 'cuma', 'cumartesi']
const MONTHS = ['ocak', 'şubat', 'mart', 'nisan', 'mayıs', 'haziran', 'temmuz', 'ağustos', 'eylül', 'ekim', 'kasım', 'aralık']
const DEFAULT_HOUR = 9, DEFAULT_MINUTE = 30

// tomorrowMorning saat söylenmeyen "yarın"dır.
export const tomorrowMorning = (now: Date) => { const at = new Date(now); at.setDate(at.getDate() + 1); at.setHours(DEFAULT_HOUR, DEFAULT_MINUTE, 0, 0); return at }

// Kelime sınırı elle yazılır: \b Türkçe harfleri harf saymaz.
const word = (body: string) => new RegExp(`(?<![\\p{L}\\p{N}.:])(?:${body})(?:['’]?(?:te|ta|de|da|ye|ya|e|a))?(?![\\p{L}\\p{N}:])`, 'iu')

const AFTER = word('(\\d{1,3}|yarım|bir) ?(dk|dakika|saat|sa) sonra')
const CLOCK = word('(?:saat )?([01]?\\d|2[0-3])[:.]([0-5]\\d)')
const HOUR = word('saat ([01]?\\d|2[0-3])')
const RELATIVE = word('bugün|yarın|öbür gün')
const DATE = word(`([12]?\\d|3[01]) (${MONTHS.join('|')})`)
const WEEKDAY = word(`(${DAYS.join('|')})(?: günü)?`)

export function parseWhen(input: string, now: Date): { at: Date; text: string } | null {
  let rest = input.trim(), found = false
  // take kalıbı metinden çıkarır; bulunan parçalar zamanı kurar.
  const take = (pattern: RegExp) => {
    const match = pattern.exec(rest)
    if (match) { found = true; rest = `${rest.slice(0, match.index)} ${rest.slice(match.index + match[0].length)}` }
    return match
  }
  const lower = (value: string) => value.toLocaleLowerCase('tr-TR')
  const at = new Date(now)
  const after = take(AFTER)
  if (after) {
    const minutes = /^d/i.test(after[2]) ? 1 : 60, count = lower(after[1]) === 'yarım' ? .5 : lower(after[1]) === 'bir' ? 1 : Number(after[1])
    at.setTime(now.getTime() + count * minutes * 60_000)
  } else {
    const relative = take(RELATIVE), date = relative ? null : take(DATE), weekday = relative || date ? null : take(WEEKDAY)
    const time = take(CLOCK) ?? take(HOUR)
    if (!found) return null
    at.setHours(time ? Number(time[1]) : DEFAULT_HOUR, time ? Number(time[2] ?? 0) : DEFAULT_MINUTE, 0, 0)
    const passed = () => at.getTime() <= now.getTime()
    if (relative) at.setDate(at.getDate() + (/^y/i.test(relative[0]) ? 1 : /^b/i.test(relative[0]) ? 0 : 2))
    else if (date) { at.setMonth(MONTHS.indexOf(lower(date[2])), Number(date[1])); if (passed() && dateKey(at) !== dateKey(now)) at.setFullYear(at.getFullYear() + 1) }
    else if (weekday) { at.setDate(at.getDate() + (DAYS.indexOf(lower(weekday[1])) - at.getDay() + 7) % 7); if (passed()) at.setDate(at.getDate() + 7) }
    else if (passed()) at.setDate(at.getDate() + 1)
  }
  return { at, text: rest.replace(/\s+/g, ' ').replace(/^[\s,.;:-]+|[\s,;:-]+$/g, '') }
}
