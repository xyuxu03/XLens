import { useQuery } from '@tanstack/react-query'
import { fetchGetCapabilities, queryKeys } from '@/api'
import { QUERY_POLICIES, withQueryPolicy } from '@/lib/query/query-policy'

export interface ConsoleCapabilitiesView {
  /** true after the backend answered; false while loading/failed (use polling). */
  ready: boolean
  /** true once the capability query settled (success or failure). */
  resolved: boolean
  /** Stream protocol version advertised by the server (0 = unsupported). */
  streamVersion: number
  scanStream: boolean
  scopeStream: boolean
  eventWindow: boolean
  compactScans: boolean
  aggregateCounts: boolean
}

/**
 * Capability detection for console realtime/compact-read features.
 *
 * Older servers omit `console`; all new features then stay off and the page
 * falls back to REST polling without special cases. The query shares the
 * existing capabilities cache with `useBackendCapabilities`.
 */
export function useConsoleCapabilities(): ConsoleCapabilitiesView {
  const query = useQuery({
    queryKey: queryKeys.meta.capabilities(),
    queryFn: ({ signal }) => fetchGetCapabilities({ signal }),
    ...withQueryPolicy(QUERY_POLICIES.capabilities),
  })
  const capabilities = query.data?.console
  const streamVersion =
    typeof capabilities?.stream_version === 'number'
      ? capabilities.stream_version
      : 0
  const resolved = !query.isPending
  const ready = resolved && !query.isError
  const supported = ready && streamVersion >= 1
  return {
    ready,
    resolved,
    streamVersion,
    scanStream: supported && capabilities?.scan_stream !== false,
    scopeStream: supported && capabilities?.scope_stream !== false,
    eventWindow: supported && capabilities?.event_window === true,
    compactScans: supported && capabilities?.compact_scans === true,
    aggregateCounts: supported && capabilities?.aggregate_counts === true,
  }
}
