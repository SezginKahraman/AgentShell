import { useCallback, useEffect, useRef, useState } from 'react'

// Yer, tarayıcı geçmişindeki bir kayıttır: kaçıncı olduğunu (at) ve nereden gelindiğini (back) taşır. Paneldeki geri düğmesi, tarayıcının geri tuşu ve Mac
// uygulamasının ⌘[ tuşu aynı kayda döner.
export interface Place { at: number; back?: { at: number; name: string } }

export const place = (): Place => { const state = window.history.state as Partial<Place> | null; return { at: state?.at ?? 0, back: state?.back } }

// kept bir yerin bırakıldığı hâlidir: kaydırma, seçili gün, açık pencere. Bellekte durur; sayfa yenilenince her yer baştan başlar.
const kept = new Map<string, unknown>()
const slot = (name: string) => `${place().at}/${name}`
export const keep = (name: string, value: unknown) => { kept.set(slot(name), value) }
// forget adı prefix ile başlayan her şeyi unutur: 'day/' takvimin tuttuğu her şeydir.
export const forget = (prefix: string) => { for (const key of kept.keys()) if (key.startsWith(slot(prefix))) kept.delete(key) }
export const forgetAll = () => kept.clear()
export const recall = <T>(name: string, initial: T): T => kept.has(slot(name)) ? kept.get(slot(name)) as T : initial

// useKept sayfadan ayrılıp geri dönünce aynı kalan durumdur. Aynı sayfa menüden yeniden açılınca initial ile başlar.
export function useKept<T>(name: string, initial: T) {
  const [value, setValue] = useState<T>(() => recall(name, initial))
  const change = useCallback((next: T) => { keep(name, next); setValue(next) }, [name])
  return [value, change] as const
}

let nameHere = () => ''
// namePlace bulunulan yerin adını söyleyen işlevi verir: bir sonraki yerin geri düğmesinde o ad yazar.
export const namePlace = (name: () => string) => { nameHere = name }

// openPlace paneldeki bir adresi açar. Aynı sayfanın adresi geçmişe kayıt eklemez. beside bir yerin öteki yüzüdür (sekme, yandaki sohbet): geri düğmesi yine ilk
// gelinen yere döner.
export function openPlace(url: string, { beside = false } = {}) {
  const here = place(), target = new URL(url, window.location.origin)
  if (target.pathname !== window.location.pathname) {
    keep(PAGE_SCROLL, page().scrollTop)
    for (const key of kept.keys()) if (Number.parseInt(key) > here.at) kept.delete(key)
    window.history.pushState({ at: here.at + 1, back: beside ? here.back : { at: here.at, name: nameHere() } }, '', url)
  } else if (target.search) window.history.replaceState(window.history.state, '', url)
  window.dispatchEvent(new PopStateEvent('popstate'))
}

export const goBack = () => { const { at, back } = place(); if (back) window.history.go(back.at - at) }

const PAGE_SCROLL = 'page-scroll', SETTLE_MS = 3000
const TOUCHES = ['wheel', 'touchmove', 'keydown', 'pointerdown'] as const
const page = () => (document.scrollingElement ?? document.documentElement) as HTMLElement

// settle kutuyu top'a kaydırır. Veri sonradan geldiği için içerik yeterince uzayana dek dener; kullanıcı kaydırınca ya da süre dolunca bırakır.
function settle(box: HTMLElement, top: number, done: () => void) {
  const aim = () => { box.scrollTop = top; if (Math.abs(box.scrollTop - top) < 2) end() }
  const observer = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(aim)
  const timer = window.setTimeout(() => end(), SETTLE_MS)
  const end = () => {
    observer?.disconnect()
    window.clearTimeout(timer)
    TOUCHES.forEach(name => window.removeEventListener(name, end, true))
    done()
  }
  TOUCHES.forEach(name => window.addEventListener(name, end, true))
  for (const child of box.children) observer?.observe(child)
  aim()
  return end
}

// usePageScroll sayfanın kaydırma yerini hatırlar: yeni bir yer baştan, dönülen yer bırakıldığı yerden görünür.
export function usePageScroll() {
  useEffect(() => {
    let frame = 0, settling = false, end = () => {}
    const remember = () => { if (!settling) keep(PAGE_SCROLL, page().scrollTop) }
    const arrive = () => {
      end()
      window.cancelAnimationFrame(frame)
      // Yeni sayfa çizilene kadar yer korunur: tarayıcının ve eski içeriğin kaydırması üstüne yazılmasın.
      const top = recall(PAGE_SCROLL, 0)
      settling = true
      frame = window.requestAnimationFrame(() => { end = settle(page(), top, () => { settling = false }) })
    }
    window.addEventListener('scroll', remember)
    window.addEventListener('popstate', arrive)
    return () => { end(); window.cancelAnimationFrame(frame); window.removeEventListener('scroll', remember); window.removeEventListener('popstate', arrive) }
  }, [])
}

// useKeptScroll kendi içinde kayan bir kutunun (pencere) yerini hatırlar.
export function useKeptScroll(name: string) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const box = ref.current!, top = recall(name, 0)
    let settling = true
    const end = settle(box, top, () => { settling = false })
    const remember = () => { if (!settling) keep(name, box.scrollTop) }
    box.addEventListener('scroll', remember)
    return () => { end(); box.removeEventListener('scroll', remember) }
  }, [name])
  return ref
}
