import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { CONFIDENCE_META, methodTone } from '../utils'

const METHOD_CLASS: Record<string, string> = {
  success: 'border-success/25 bg-success/10 text-success',
  warning: 'border-warning/25 bg-warning/10 text-warning',
  info: 'border-info/25 bg-info/10 text-info',
  neutral: 'bg-muted text-muted-foreground',
}

export function MethodBadge({ method }: { method: string }) {
  return (
    <Badge
      variant='outline'
      className={cn('font-mono text-xs', METHOD_CLASS[methodTone(method)])}
    >
      {method.toUpperCase()}
    </Badge>
  )
}

export function ConfidenceBadge({ confidence }: { confidence: string }) {
  const meta = CONFIDENCE_META[confidence] ?? {
    label: confidence,
    tone: 'neutral' as const,
  }
  return (
    <Badge variant='outline' className={cn('text-xs', METHOD_CLASS[meta.tone])}>
      {meta.label}
    </Badge>
  )
}
