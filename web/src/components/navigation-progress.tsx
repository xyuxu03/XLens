import { useEffect, useRef } from 'react'
import { useRouterState } from '@tanstack/react-router'
import LoadingBar, { type LoadingBarRef } from 'react-top-loading-bar'

/**
 * Only show the top bar once navigation has been pending for a beat. Cached /
 * fast routes commit within a frame or two, so starting the bar immediately
 * would flash a sliver of progress for navigations the user can't perceive.
 */
const SHOW_DELAY_MS = 120

export function NavigationProgress() {
  const ref = useRef<LoadingBarRef>(null)
  // Subscribe to status only: the full router state changes on every
  // location/search update and would re-render the bar for no reason.
  const status = useRouterState({ select: (state) => state.status })
  const timerRef = useRef<number | null>(null)
  const startedRef = useRef(false)

  useEffect(() => {
    const clearTimer = () => {
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current)
        timerRef.current = null
      }
    }

    if (status === 'pending') {
      if (startedRef.current || timerRef.current !== null) return
      timerRef.current = window.setTimeout(() => {
        timerRef.current = null
        startedRef.current = true
        ref.current?.continuousStart()
      }, SHOW_DELAY_MS)
      return clearTimer
    }

    clearTimer()
    // Only complete a bar we actually started, otherwise a quick navigation
    // would briefly paint an empty progress bar.
    if (startedRef.current) {
      startedRef.current = false
      ref.current?.complete()
    }
  }, [status])

  useEffect(
    () => () => {
      if (timerRef.current !== null) window.clearTimeout(timerRef.current)
    },
    []
  )

  return (
    <LoadingBar
      color='var(--primary)'
      ref={ref}
      shadow={true}
      height={2}
      aria-hidden='true'
    />
  )
}
