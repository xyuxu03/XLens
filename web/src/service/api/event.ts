import { request } from '../request';

/** list scan events (GET /scans/:id/events?since&limit) — bare array */
export function fetchScanEvents(scanId: string, since = 0, limit = 200) {
  return request<Api.Event.ScanEvent[]>({ url: `/scans/${scanId}/events`, params: { since, limit } });
}

const isMockEnabled = import.meta.env.DEV && import.meta.env.VITE_ENABLE_MOCK === 'Y';

const EVENT_TYPES: Api.Event.ScanEventType[] = [
  'scan_started',
  'scan_completed',
  'scan_failed',
  'scan_cancelled',
  'scan_paused',
  'scan_resumed',
  'stage_started',
  'stage_done',
  'stage_failed',
  'stage_cancelled',
  'stage_appended',
  'stage_feedback',
  'jobs_enqueued',
  'asset_discovered'
];

/**
 * Subscribe to a scan's event stream. Returns an unsubscribe function.
 *
 * Real backend: uses the SSE endpoint (GET /scans/:id/stream) which replays since the
 * cursor then streams live events. MSW mock: EventSource cannot be intercepted, so we
 * poll the /events endpoint incrementally (same source data, just pulled).
 */
export function subscribeScanEvents(
  scanId: string,
  onEvent: (e: Api.Event.ScanEvent) => void,
  opts: { intervalMs?: number } = {}
): () => void {
  if (isMockEnabled) {
    return pollEvents(scanId, onEvent, opts.intervalMs ?? 3000);
  }
  return streamEvents(scanId, onEvent);
}

/** SSE-based subscription (real backend). */
function streamEvents(scanId: string, onEvent: (e: Api.Event.ScanEvent) => void): () => void {
  if (typeof EventSource === 'undefined') {
    return () => {};
  }
  const es = new EventSource(`/api/v1/scans/${scanId}/stream?since=0`);
  const handler = (ev: MessageEvent) => {
    try {
      onEvent(JSON.parse(ev.data) as Api.Event.ScanEvent);
    } catch {
      // ignore malformed frames / keepalive comments
    }
  };
  es.addEventListener('message', handler);
  EVENT_TYPES.forEach(t => es.addEventListener(t, handler as EventListener));
  return () => es.close();
}

/** polling-based subscription (MSW mock). */
function pollEvents(scanId: string, onEvent: (e: Api.Event.ScanEvent) => void, intervalMs: number): () => void {
  let latestSeq = 0;
  let stopped = false;

  async function tick() {
    if (stopped) return;
    const { data, error } = await fetchScanEvents(scanId, latestSeq);
    if (!error && data) {
      for (const e of data) {
        onEvent(e);
        if (e.seq > latestSeq) latestSeq = e.seq;
      }
    }
    if (!stopped) setTimeout(tick, intervalMs);
  }

  tick();
  return () => {
    stopped = true;
  };
}
