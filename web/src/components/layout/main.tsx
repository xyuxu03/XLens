import { cn } from '@/lib/utils'

type MainProps = React.HTMLAttributes<HTMLDivElement> & {
  fixed?: boolean
  fluid?: boolean
  ref?: React.Ref<HTMLDivElement>
}

export function Main({ fixed, className, fluid, ...props }: MainProps) {
  return (
    <div
      data-slot='main'
      data-layout={fixed ? 'fixed' : 'auto'}
      className={cn(
        'min-w-0 px-4 py-6',
        'flex min-h-0 w-full flex-1 flex-col',

        // If layout is fixed, make the main container own its internal panes
        fixed && 'overflow-hidden',

        // If layout is not fluid, set the max-width
        !fluid &&
          '@7xl/content:mx-auto @7xl/content:w-full @7xl/content:max-w-7xl',
        className
      )}
      {...props}
    />
  )
}
