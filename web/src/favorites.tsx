import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'
import { Bot, ClipboardList, FileText, Globe2, MessageSquareText, Star, X } from 'lucide-react'
import type { AgentShellApi } from './api/client'
import type { Favorite, FavoriteKind } from './types'
import { cn, iconButtonGhost } from './ui'

const FavoritesContext = createContext<{ list: Favorite[]; toggle: (favorite: Favorite) => void } | null>(null)
export const FavoritesProvider = FavoritesContext.Provider

const same = (a: Favorite, b: Pick<Favorite, 'kind' | 'id'>) => a.kind === b.kind && a.id === b.id

// useFavorites yıldızlı kayıtları okur ve değiştirir. Tık hemen görünür; sunucu kabul etmezse eski hâline döner.
export function useFavorites(api: Pick<AgentShellApi, 'favorites' | 'setFavorite'> | null, onError: (message: string) => void) {
  const [list, setList] = useState<Favorite[]>([])
  const reload = useCallback(async () => { if (api) try { setList(await api.favorites()) } catch { /* okunamazsa eldeki kalır */ } }, [api])
  useEffect(() => { void reload() }, [reload])
  const toggle = useCallback((favorite: Favorite) => {
    if (!api) return
    const on = !list.some(item => same(item, favorite))
    setList(on ? [favorite, ...list] : list.filter(item => !same(item, favorite)))
    api.setFavorite(favorite, on).then(setList, (cause: unknown) => { onError(cause instanceof Error ? cause.message : 'Favori kaydedilemedi'); void reload() })
  }, [api, list, onError, reload])
  return { list, toggle, reload }
}

// useFavorite bir kaydın yıldızıdır; favorilerin olmadığı yerde (tek başına çizilen bileşen) null döner.
export function useFavorite(favorite: Favorite) {
  const context = useContext(FavoritesContext)
  return context && { on: context.list.some(item => same(item, favorite)), toggle: () => context.toggle(favorite) }
}

export const favoriteLabel = (on: boolean) => on ? 'Favorilerden çıkar' : 'Favorilere ekle'

// StarButton bir kaydı favorilere ekler ya da çıkarır. quiet satır içindeki yıldızdır: yıldızlı değilse yalnız satırın üstüne gelince görünür (görünürlüğü className verir).
export function StarButton({ kind, id, title, className, quiet }: Favorite & { className?: string; quiet?: string }) {
  const star = useFavorite({ kind, id, title })
  if (!star) return null
  return <button type="button" aria-pressed={star.on} aria-label={`${title}: ${favoriteLabel(star.on)}`} title={favoriteLabel(star.on)} data-testid={`star-${kind}-${id}`}
    className={cn(iconButtonGhost, 'shrink-0', className, star.on ? 'text-amber hover:text-amber [&_svg]:fill-current' : quiet)} onClick={event => { event.stopPropagation(); star.toggle() }}><Star aria-hidden="true" /></button>
}

const ICONS: Record<FavoriteKind, ReactNode> = { item: <ClipboardList />, chat: <Bot />, http: <Globe2 />, message: <MessageSquareText />, page: <FileText /> }

// SHOWN kenar çubuğunda açılmadan görünen favori sayısıdır.
const SHOWN = 5

// FavoriteLinks kenar çubuğundaki favorilerdir, son eklenen üstte.
export function FavoriteLinks({ items, onOpen, onRemove, labelClass }: { items: Favorite[]; onOpen: (favorite: Favorite) => void; onRemove: (favorite: Favorite) => void; labelClass: string }) {
  const [all, setAll] = useState(false)
  if (!items.length) return null
  return <section aria-label="Favoriler" data-testid="favorites" className="mb-[22px]">
    <div className={labelClass}>Favoriler</div>
    {(all ? items : items.slice(0, SHOWN)).map(item => <div key={`${item.kind}/${item.id}`} className="group/fav relative flex items-center rounded-lg hover:bg-hover">
      <button type="button" title={item.title} className="flex min-h-8 min-w-0 flex-1 cursor-pointer items-center gap-2 border-0 bg-transparent pr-1 pl-2.5 text-left text-[13px] group-hover/fav:pr-8 group-focus-within/fav:pr-8 max-[880px]:pr-8 text-secondary hover:text-strong [&_svg]:size-4 [&_svg]:shrink-0 [&_svg]:text-muted" onClick={() => onOpen(item)}>{ICONS[item.kind]}<span className="min-w-0 truncate">{item.title}</span></button>
      <button type="button" aria-label={`${item.title}: ${favoriteLabel(true)}`} title={favoriteLabel(true)} className={cn(iconButtonGhost, 'absolute right-1 size-7 opacity-0 group-hover/fav:opacity-100 focus-visible:opacity-100 max-[880px]:opacity-100')} onClick={() => onRemove(item)}><X aria-hidden="true" /></button>
    </div>)}
    {items.length > SHOWN && <button type="button" aria-expanded={all} className="cursor-pointer border-0 bg-transparent px-2.5 py-1.5 text-[13px] font-semibold text-blue-text hover:underline" onClick={() => setAll(!all)}>{all ? 'Daha az' : `Hepsi (${items.length})`}</button>}
  </section>
}
