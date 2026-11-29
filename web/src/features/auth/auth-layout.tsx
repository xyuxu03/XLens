import { Logo } from '@/assets/logo'
import { ThemeSwitch } from '@/components/theme-switch'

type AuthLayoutProps = {
  children: React.ReactNode
}

export function AuthLayout({ children }: AuthLayoutProps) {
  return (
    <div className='relative container grid min-h-svh max-w-none items-center justify-center px-4'>
      <div className='absolute top-4 right-4'>
        <ThemeSwitch />
      </div>
      <div className='mx-auto flex w-full flex-col justify-center space-y-6 py-8 sm:p-8'>
        <div className='flex flex-col items-center gap-3 text-center'>
          <div className='flex items-center gap-2'>
            <Logo className='size-8' />
            <span className='text-2xl font-semibold tracking-tight'>XLens</span>
          </div>
          <p className='text-sm text-muted-foreground'>
            攻击面资产收集、扫描与智能分析平台
          </p>
        </div>
        {children}
      </div>
    </div>
  )
}
