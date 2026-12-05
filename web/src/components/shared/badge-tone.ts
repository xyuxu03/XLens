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
      success: 'border-success/25 bg-success/10 text-success',
      info: 'border-info/25 bg-info/10 text-info',
      warning: 'border-warning/25 bg-warning/10 text-warning',
      destructive: 'border-destructive/25 bg-destructive/10 text-destructive',
      neutral: 'bg-muted text-muted-foreground',
    },
  },
  defaultVariants: { tone: 'neutral' },
})

export type BadgeTone = NonNullable<
  VariantProps<typeof badgeToneStyles>['tone']
>
