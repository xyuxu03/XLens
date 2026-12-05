import type { ReactNode } from 'react'
import { Logo } from '@/assets/logo'
import { ThemeSwitch } from '@/components/theme-switch'

export function AuthLayout({ children }: { children: ReactNode }) {
  return (
    <main className='relative grid min-h-svh place-items-center bg-muted/20 p-4'>
      <div className='absolute end-4 top-4 flex items-center gap-1'>
        <ThemeSwitch />
      </div>
      <div className='w-full max-w-sm'>{children}</div>
    </main>
  )
}

/**
 * Shared card header for the auth pages (sign-in, first-run setup): the
 * product mark plus the platform name, centered. An optional subtitle carries
 * page-specific guidance; sign-in stays bare.
 */
export function AuthBrand({ subtitle }: { subtitle?: string }) {
  return (
    <div className='flex w-full flex-col items-center gap-2 text-center'>
      <Logo aria-hidden='true' alt='' className='size-12' />
      <div className='text-xl font-semibold tracking-tight'>XLens 管理平台</div>
      {subtitle ? (
        <p className='text-sm text-muted-foreground'>{subtitle}</p>
      ) : null}
    </div>
  )
}
