import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { actionStatusMeta, type AITone, runStatusMeta } from '../utils'

const TONE_CLASS: Record<AITone, string> = {
  success: 'border-success/25 bg-success/10 text-success',
  warning: 'border-warning/25 bg-warning/10 text-warning',
  destructive: 'border-destructive/25 bg-destructive/10 text-destructive',
  info: 'border-info/25 bg-info/10 text-info',
  neutral: 'bg-muted text-muted-foreground',
}

export function AIStatusBadge({
  status,
  kind = 'run',
}: {
  status: string
  kind?: 'run' | 'action'
}) {
  const meta = kind === 'run' ? runStatusMeta(status) : actionStatusMeta(status)
  return (
    <Badge variant='outline' className={cn('text-xs', TONE_CLASS[meta.tone])}>
      {meta.label}
    </Badge>
  )
}
