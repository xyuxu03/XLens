import { useEffect, useState } from 'react'
import { SKELETON_SHOW_DELAY_MS } from './table-density'

/** Rough height of everything around the table (page header, toolbar, pager). */
const TABLE_CHROME_HEIGHT = 320

/**
 * Measures the scroll pane that owns the table (the app shell uses
 * `[data-slot="app-scroll"]`), falling back to the viewport. Updates are
 * delivered asynchronously through ResizeObserver so no state is written during
 * the effect body.
 */
export function useAvailableTableHeight(
  containerRef: React.RefObject<HTMLElement | null>
) {
  const [availableHeight, setAvailableHeight] = useState(() =>
    typeof window === 'undefined'
      ? 0
      : Math.max(window.innerHeight - TABLE_CHROME_HEIGHT, 0)
  )

  useEffect(() => {
    const node = containerRef.current
    if (!node) return

    const scrollPane = node.closest<HTMLElement>('[data-slot="app-scroll"]')
    const measure = () => {
      const viewportHeight = scrollPane?.clientHeight || window.innerHeight
      setAvailableHeight(Math.max(viewportHeight - TABLE_CHROME_HEIGHT, 0))
    }

    // First measurement is deferred to the next frame; ResizeObserver only
    // reports after layout, so this never writes state during render/effect.
    const frame = requestAnimationFrame(measure)
    const observer =
      typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(measure)
    if (observer) {
      observer.observe(scrollPane ?? document.documentElement)
    }
    window.addEventListener('resize', measure)

    return () => {
      cancelAnimationFrame(frame)
      observer?.disconnect()
      window.removeEventListener('resize', measure)
    }
  }, [containerRef])

  return availableHeight
}

/**
 * Delays the visible skeleton so fast responses don't flash a loader. The
 * placeholder rows are still mounted (just transparent) while the flag is
 * false, which keeps the layout stable.
 */
export function useDelayedSkeleton(
  active: boolean,
  delay = SKELETON_SHOW_DELAY_MS
) {
  const [visible, setVisible] = useState(false)

  useEffect(() => {
    if (!active) {
      const reset = window.setTimeout(() => setVisible(false), 0)
      return () => window.clearTimeout(reset)
    }

    const timer = window.setTimeout(() => setVisible(true), delay)
    return () => window.clearTimeout(timer)
  }, [active, delay])

  return active && visible
}
