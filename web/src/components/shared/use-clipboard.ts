import { useCallback, useEffect, useRef, useState } from 'react'

/**
 * Copies text to the clipboard and tracks a short-lived `copied` flag for UI
 * feedback (icon swap, accessible name change, ...).
 *
 * `copy` resolves to `true` when the value was written, `false` when the
 * Clipboard API is unavailable or rejected the write.
 */
export function useCopyToClipboard(resetDelay: number = 2000) {
  const [copied, setCopied] = useState(false)
  const timer = useRef<number | undefined>(undefined)

  useEffect(() => {
    return () => window.clearTimeout(timer.current)
  }, [])

  const copy = useCallback(
    async (value: string) => {
      try {
        await navigator.clipboard.writeText(value)
      } catch {
        return false
      }
      setCopied(true)
      window.clearTimeout(timer.current)
      timer.current = window.setTimeout(() => setCopied(false), resetDelay)
      return true
    },
    [resetDelay]
  )

  return { copied, copy }
}
