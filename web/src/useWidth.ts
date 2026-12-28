import { useEffect, useRef, useState } from 'react'

// useWidth bir kutunun iç genişliğidir ve kutu büyüyüp küçüldükçe değişir; ölçülene kadar fallback'tir.
export function useWidth(fallback: number) {
  const ref = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(fallback)
  useEffect(() => {
    if (!ref.current || typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(([entry]) => setWidth(entry.contentRect.width || fallback))
    observer.observe(ref.current)
    return () => observer.disconnect()
  }, [fallback])
  return [ref, width] as const
}
