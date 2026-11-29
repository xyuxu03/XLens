/** Finding severity levels, plus `unknown` for unmapped API values. */
export type Severity = 'critical' | 'high' | 'medium' | 'low' | 'info'

const KNOWN_SEVERITIES: readonly Severity[] = [
  'critical',
  'high',
  'medium',
  'low',
  'info',
]

/** Normalizes an API severity string to a known `Severity`, `unknown` otherwise. */
export function toSeverity(value: string): Severity | 'unknown' {
  const normalized = value.trim().toLowerCase() as Severity
  return KNOWN_SEVERITIES.includes(normalized) ? normalized : 'unknown'
}
