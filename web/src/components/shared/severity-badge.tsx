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
        'border-severity-critical-border/40 bg-severity-critical-soft text-severity-critical',
      high: 'border-severity-high-border/40 bg-severity-high-soft text-severity-high',
      medium:
        'border-severity-medium-border/40 bg-severity-medium-soft text-severity-medium',
      low: 'border-severity-low-border/40 bg-severity-low-soft text-severity-low',
      info: 'border-severity-info-border/40 bg-severity-info-soft text-severity-info',
      neutral: 'border-border bg-muted/50 text-muted-foreground',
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
