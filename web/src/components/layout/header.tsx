import { useEffect, useState } from 'react'
import { cn } from '@/lib/utils'
import { Separator } from '@/components/ui/separator'
import { SidebarTrigger } from '@/components/ui/sidebar'

type HeaderProps = React.HTMLAttributes<HTMLElement> & {
  fixed?: boolean
  ref?: React.Ref<HTMLElement>
}

export function Header({ className, fixed, children, ...props }: HeaderProps) {
  const [scrolled, setScrolled] = useState(false)

  useEffect(() => {
    if (!fixed) return
    let frame = 0
    const onScroll = () => {
      if (frame) return
      frame = requestAnimationFrame(() => {
        frame = 0
        const offset =
          document.body.scrollTop || document.documentElement.scrollTop
        const next = offset > 10
        setScrolled((previous) => (previous === next ? previous : next))
      })
    }
    onScroll()
    document.addEventListener('scroll', onScroll, { passive: true })
    return () => {
      document.removeEventListener('scroll', onScroll)
      if (frame) cancelAnimationFrame(frame)
    }
  }, [fixed])

  return (
    <header
      data-slot='app-header'
      data-fixed={fixed ? 'true' : undefined}
      className={cn(
        'z-50 h-14 transition-[box-shadow] duration-[var(--motion-normal)] ease-standard',
        fixed && 'header-fixed peer/header sticky top-0 w-[inherit]',
        fixed && scrolled ? 'shadow' : 'shadow-none',
        className
      )}
      {...props}
    >
      <div
        className={cn(
          'relative flex h-full items-center gap-2 p-2 sm:gap-3 sm:px-3',
          fixed &&
            scrolled &&
            'after:absolute after:inset-0 after:-z-10 after:bg-background/20 after:backdrop-blur-lg'
        )}
      >
        <SidebarTrigger
          variant='outline'
          className='max-md:scale-125 md:hidden'
        />
        <Separator orientation='vertical' className='h-6 md:hidden' />
        {children}
      </div>
    </header>
  )
}
