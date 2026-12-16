import { cva, type VariantProps } from 'class-variance-authority'

/**
 * Shared tone recipe for outline-style badges (`border-* /25 bg-* /10 text-*`).
 * One UI semantic — badge tone — with one implementation; domain components
 * (method/confidence/change kinds, ...) keep their own status→tone mappings
 * and only reference these classes.
 */
export const badgeToneStyles = cva('', {
  variants: {
    tone: {
      success:
        'border-status-success-border/40 bg-status-success-soft text-status-success',
      info: 'border-status-running-border/40 bg-status-running-soft text-status-running',
      warning:
        'border-status-waiting-border/40 bg-status-waiting-soft text-status-waiting',
      destructive:
        'border-status-danger-border/40 bg-status-danger-soft text-status-danger',
      neutral: 'border-border bg-status-neutral-soft text-status-neutral',
    },
  },
  defaultVariants: { tone: 'neutral' },
})

export type BadgeTone = NonNullable<
  VariantProps<typeof badgeToneStyles>['tone']
>
