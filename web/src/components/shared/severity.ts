/**
 * Finding severity levels known to the console. Unmapped API values are not
 * part of this union; `toSeverity` normalizes them to `'unknown'`.
 */
export type Severity = 'critical' | 'high' | 'medium' | 'low' | 'info'

/** Canonical severity order, most severe first (charts, filters, legends). */
export const SEVERITY_ORDER = [
  'critical',
  'high',
  'medium',
  'low',
  'info',
] as const

const KNOWN_SEVERITIES: readonly Severity[] = SEVERITY_ORDER

/** Canonical Chinese labels shared by badges, charts, filters and legends. */
export const SEVERITY_LABELS: Record<Severity, string> = {
  critical: '严重',
  high: '高危',
  medium: '中危',
  low: '低危',
  info: '信息',
}

/** Normalizes an API severity string to a known `Severity`, `unknown` otherwise. */
export function toSeverity(value: string): Severity | 'unknown' {
  const normalized = value.trim().toLowerCase() as Severity
  return KNOWN_SEVERITIES.includes(normalized) ? normalized : 'unknown'
}
