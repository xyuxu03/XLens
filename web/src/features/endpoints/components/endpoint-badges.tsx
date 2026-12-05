import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { badgeToneStyles } from '@/components/shared/badge-tone'
import { CONFIDENCE_META, methodTone } from '../utils'

export function MethodBadge({ method }: { method: string }) {
  return (
    <Badge
      variant='outline'
      className={cn(
        'font-mono text-xs',
        badgeToneStyles({ tone: methodTone(method) })
      )}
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
    <Badge
      variant='outline'
      className={cn('text-xs', badgeToneStyles({ tone: meta.tone }))}
    >
      {meta.label}
    </Badge>
  )
}
