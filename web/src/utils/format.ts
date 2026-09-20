import dayjs from 'dayjs';
import relativeTime from 'dayjs/plugin/relativeTime';
import duration from 'dayjs/plugin/duration';

dayjs.extend(relativeTime);
dayjs.extend(duration);

/** format ISO string to YYYY-MM-DD HH:mm:ss */
export function formatDateTime(iso?: string | null): string {
  if (!iso) return '—';
  return dayjs(iso).format('YYYY-MM-DD HH:mm:ss');
}

/** format ISO string to a short relative time (e.g. "3 minutes ago") */
export function formatFromNow(iso?: string | null): string {
  if (!iso) return '—';
  return dayjs(iso).fromNow();
}

/** human-readable duration between two ISO timestamps (or until now if no end) */
export function formatDuration(startIso?: string | null, endIso?: string | null): string {
  if (!startIso) return '—';
  const start = dayjs(startIso);
  const end = endIso ? dayjs(endIso) : dayjs();
  const ms = end.diff(start);
  if (ms < 0) return '—';
  const d = dayjs.duration(ms);
  const h = Math.floor(d.asHours());
  const m = d.minutes();
  const s = d.seconds();
  if (h > 0) return `${h}h ${m}m ${s}s`;
  if (m > 0) return `${m}m ${s}s`;
  return `${s}s`;
}

/** scan status → { color, label } for NTag */
export function scanStatusMeta(status: Api.Scan.ScanStatus): { color: 'default' | 'success' | 'warning' | 'error' | 'info'; label: string } {
  const map: Record<Api.Scan.ScanStatus, { color: 'default' | 'success' | 'warning' | 'error' | 'info'; label: string }> = {
    pending: { color: 'default', label: 'Pending' },
    running: { color: 'info', label: 'Running' },
    pausing: { color: 'warning', label: 'Pausing' },
    paused: { color: 'warning', label: 'Paused' },
    cancelling: { color: 'warning', label: 'Cancelling' },
    completed: { color: 'success', label: 'Completed' },
    failed: { color: 'error', label: 'Failed' },
    cancelled: { color: 'default', label: 'Cancelled' }
  };
  return map[status] || { color: 'default', label: status };
}

/** stage status → { color, label } */
export function stageStatusMeta(status: Api.Scan.StageStatus): { color: 'default' | 'success' | 'warning' | 'error' | 'info'; label: string } {
  const map: Record<Api.Scan.StageStatus, { color: 'default' | 'success' | 'warning' | 'error' | 'info'; label: string }> = {
    pending: { color: 'default', label: 'Pending' },
    running: { color: 'info', label: 'Running' },
    done: { color: 'success', label: 'Done' },
    failed: { color: 'error', label: 'Failed' },
    cancelled: { color: 'default', label: 'Cancelled' }
  };
  return map[status] || { color: 'default', label: status };
}

/** progress percentage 0-100 */
export function progressPercent(done: number, total: number): number {
  if (!total) return 0;
  return Math.round((done / total) * 100);
}

/** format a Go time.Duration (serialized as nanoseconds) into a human string */
export function formatNsDuration(ns?: number | null): string {
  if (!ns || ns <= 0) return '—';
  return dayjs.duration(ns / 1e6).humanize();
}

/** bytes-aware address count (K/M/B) */
export function formatCount(n?: number | null): string {
  if (n === null || n === undefined) return '—';
  if (n >= 1e9) return `${(n / 1e9).toFixed(2)}B`;
  if (n >= 1e6) return `${(n / 1e6).toFixed(2)}M`;
  if (n >= 1e3) return `${(n / 1e3).toFixed(1)}K`;
  return String(n);
}

/** map an asset type to the best-fit profile query kind (domain|ip|cidr|webapp|service) */
export function profileKindForAssetType(type: Api.Asset.AssetType): Api.Meta.ProfileKind {
  switch (type) {
    case 'ip':
    case 'asn':
      return 'ip';
    case 'cidr':
      return 'cidr';
    case 'url':
    case 'webapp':
      return 'webapp';
    case 'service':
    case 'port':
      return 'service';
    default:
      return 'domain';
  }
}
