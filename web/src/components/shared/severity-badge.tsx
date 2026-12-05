import { cva } from 'class-variance-authority'
import {
  CircleAlertIcon,
  CircleHelpIcon,
  CircleMinusIcon,
  InfoIcon,
  OctagonAlertIcon,
  TriangleAlertIcon,
  type LucideIcon,
} from 'lucide-react'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { SEVERITY_LABELS, type Severity, toSeverity } from './severity'

const severityStyles = cva('', {
  variants: {
    severity: {
      critical:
        'border-severity-critical/25 bg-severity-critical/10 text-severity-critical',
      high: 'border-severity-high/25 bg-severity-high/10 text-severity-high',
      medium:
        'border-severity-medium/25 bg-severity-medium/10 text-severity-medium',
      low: 'border-severity-low/25 bg-severity-low/10 text-severity-low',
      info: 'border-severity-info/25 bg-severity-info/10 text-severity-info',
      neutral: 'bg-muted text-muted-foreground',
    },
  },
  defaultVariants: { severity: 'neutral' },
})

const SEVERITY_META: Record<Severity, { label: string; icon: LucideIcon }> = {
  critical: { label: SEVERITY_LABELS.critical, icon: OctagonAlertIcon },
  high: { label: SEVERITY_LABELS.high, icon: TriangleAlertIcon },
  medium: { label: SEVERITY_LABELS.medium, icon: CircleAlertIcon },
  low: { label: SEVERITY_LABELS.low, icon: CircleMinusIcon },
  info: { label: SEVERITY_LABELS.info, icon: InfoIcon },
}

type SeverityBadgeProps = React.ComponentProps<typeof Badge> & {
  severity: string
}

/**
 * Severity badge with an icon and an uppercase label, so severity is never
 * conveyed by color alone.
 */
export function SeverityBadge({
  severity,
  className,
  ...props
}: SeverityBadgeProps) {
  const key = toSeverity(severity)
  const isKnown = key !== 'unknown'
  const meta = isKnown ? SEVERITY_META[key] : null
  const Icon = meta?.icon ?? CircleHelpIcon

  return (
    <Badge
      variant='outline'
      data-severity={key}
      className={cn(
        severityStyles({ severity: isKnown ? key : 'neutral' }),
        className
      )}
      {...props}
    >
      <Icon aria-hidden='true' />
      {meta?.label ?? '未知'}
    </Badge>
  )
}
