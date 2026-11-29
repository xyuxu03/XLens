/**
 * 漏洞严重度的顺序与图表配色。
 * Tag 的语义色（error/warning/info）在 components/custom/asset/catalog.ts 的
 * SEVERITY_STYLE；图表(Naive 外)不吃语义色，需要具体色值，收在这一处。
 */
export const SEVERITY_ORDER = ['critical', 'high', 'medium', 'low', 'info'] as const;

export type Severity = (typeof SEVERITY_ORDER)[number];

export const SEVERITY_CHART_COLORS: Record<Severity, string> = {
  critical: '#b91c1c',
  high: '#dc2626',
  medium: '#d97706',
  low: '#0ea5e9',
  info: '#64748b'
};
